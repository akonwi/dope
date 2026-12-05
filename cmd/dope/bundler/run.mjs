// Written by `dope` into web/node_modules/.dope/. DO NOT EDIT.
//
// Runs Vite for a dope app with dope's configuration, so the app has no
// Vite config of its own:
//
//   run.mjs dev   <app-dir> <port>   serve web/ on 127.0.0.1:<port>
//   run.mjs build <app-dir>          build web/ into web/dist
//   run.mjs check <app-dir>          type-check web/ with tsc, emitting nothing
//
// Every index.html under web/ is a page, served at its folder's path. The
// app's public/ is the public directory. Known framework plugins listed in
// web/package.json are turned on, and web/bundle.config.{ts,js,mjs,mts} may
// add plugins and settings; dope's own settings win.
import fs from "node:fs";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { importsPackage } from "./imports.mjs";

const [mode, appArg, portArg] = process.argv.slice(2);
const app = path.resolve(appArg ?? ".");
const web = path.join(app, "web");
const fail = (message) => {
  console.error(`dope: ${message}`);
  process.exit(1);
};

if (mode === "check") {
  const require = createRequire(path.join(web, "package.json"));
  let manifest;
  try {
    manifest = require.resolve("typescript/package.json");
  } catch {
    fail("web/tsconfig.json needs typescript: add it to web/package.json's devDependencies");
  }
  const pkg = JSON.parse(fs.readFileSync(manifest, "utf8"));
  const bin = path.join(path.dirname(manifest), typeof pkg.bin === "string" ? pkg.bin : pkg.bin.tsc);
  const tsc = (args, options = { stdio: "inherit" }) => spawnSync(process.execPath, [bin, ...args], { cwd: web, ...options });
  const root = path.join(web, "tsconfig.json");
  if (!(showConfig(tsc, root).references?.length > 0)) {
    process.exit(tsc(["--noEmit", "-p", "tsconfig.json"]).status ?? 1);
  }
  // A config with project references, like Vite's solution-style
  // tsconfig.json ("files": [] and references to tsconfig.app.json and
  // tsconfig.node.json), checks nothing on its own with -p: only build
  // mode (-b) checks the referenced projects. Build mode writes
  // .tsbuildinfo files and the outputs of composite projects, which
  // referencing projects read, so build wrappers of the projects instead,
  // with everything they would write redirected into node_modules/.dope/tsc.
  const scratch = path.join(web, "node_modules", ".dope", "tsc");
  fs.rmSync(scratch, { recursive: true, force: true });
  fs.mkdirSync(scratch, { recursive: true });
  const wrappers = new Map();
  const wrap = (config) => {
    if (wrappers.has(config)) return wrappers.get(config);
    const id = String(wrappers.size);
    const wrapper = path.join(scratch, `${id}.json`);
    wrappers.set(config, wrapper);
    const shown = showConfig(tsc, config);
    const options = shown.compilerOptions ?? {};
    const dir = path.dirname(config);
    const own = { incremental: true, tsBuildInfoFile: path.join(scratch, `${id}.tsbuildinfo`) };
    if (options.composite) {
      // Referencing projects read its declarations, so it emits them,
      // and nothing else, out of the app.
      const out = path.join(scratch, `${id}-out`);
      Object.assign(own, { noEmit: false, emitDeclarationOnly: true });
      // outFile (one bundle, for amd or system modules) can't be combined
      // with outDir or declarationDir.
      if (options.outFile) own.outFile = path.join(out, path.basename(options.outFile));
      else Object.assign(own, { outDir: out, declarationDir: out });
      if (options.rootDir === undefined) own.rootDir = dir;
    } else {
      Object.assign(own, { noEmit: true });
      if (options.emitDeclarationOnly) own.emitDeclarationOnly = false;
    }
    const references = (shown.references ?? []).map((reference) => {
      let target = path.resolve(dir, reference.path);
      if (fs.statSync(target, { throwIfNoEntry: false })?.isDirectory()) target = path.join(target, "tsconfig.json");
      return { path: wrap(target) };
    });
    // The project's files, as tsc resolved them from its include, files and
    // exclude: those would otherwise resolve from the wrapper's folder.
    const files = (shown.files ?? []).map((file) => path.resolve(dir, file));
    fs.writeFileSync(wrapper, JSON.stringify({ extends: config, compilerOptions: own, files, include: [], references }, null, 2));
    return wrapper;
  };
  process.exit(tsc(["-b", wrap(root)]).status ?? 1);
}

// The config tsc resolves from a tsconfig file, with its extends applied.
function showConfig(tsc, config) {
  const result = tsc(["--showConfig", "-p", config], { encoding: "utf8" });
  if (result.status !== 0) {
    process.stdout.write(result.stdout ?? "");
    process.stderr.write(result.stderr ?? "");
    process.exit(result.status ?? 1);
  }
  return JSON.parse(result.stdout);
}

const vite = await import("vite");

// Framework plugins, by package name and export.
const known = [
  ["@vitejs/plugin-react", "default"],
  ["@vitejs/plugin-react-swc", "default"],
  ["@preact/preset-vite", "default"],
  ["vite-plugin-solid", "default"],
  ["@vitejs/plugin-vue", "default"],
  ["@sveltejs/vite-plugin-svelte", "svelte"],
  ["@tailwindcss/vite", "default"],
];

const configFile = ["ts", "mts", "js", "mjs"]
  .map((ext) => path.join(web, `bundle.config.${ext}`))
  .find((file) => fs.existsSync(file));
const configSource = configFile ? fs.readFileSync(configFile, "utf8") : "";

const pkg = JSON.parse(fs.readFileSync(path.join(web, "package.json"), "utf8"));
const deps = { ...pkg.dependencies, ...pkg.devDependencies };
const plugins = [];
for (const [name, exported] of known) {
  // A plugin the config file imports is configured there. Only imports
  // count: a comment or a string that mentions the plugin doesn't.
  if (!deps[name] || importsPackage(configSource, name)) continue;
  const module = await import(name);
  plugins.push(module[exported]());
}

// Pages: every index.html under web/, outside node_modules, dist, and dot
// folders.
const input = {};
const walk = (dir) => {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.name.startsWith(".")) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (dir === web && (entry.name === "node_modules" || entry.name === "dist")) continue;
      if (entry.name === "node_modules") continue;
      walk(full);
    } else if (entry.name === "index.html") {
      // Distinct for every folder: the root page is "index", web/a/b's
      // "a/b/index".
      const rel = path.relative(web, dir).split(path.sep).join("/");
      input[rel === "" ? "index" : `${rel}/index`] = full;
    }
  }
};
walk(web);
if (Object.keys(input).length === 0) {
  fail("web/ has no pages: add web/index.html (served at /) or a folder with an index.html");
}

const command = mode === "dev" ? "serve" : "build";
let user = {};
if (configFile) {
  const loaded = await vite.loadConfigFromFile({ command, mode: mode === "dev" ? "development" : "production" }, configFile, web);
  user = loaded?.config ?? {};
}

const publicDir = path.join(app, "public");
// dope::bundle caches /assets/ for a year: it must hold only hashed output.
if (mode === "build" && fs.existsSync(path.join(publicDir, "assets"))) {
  fail("public/assets/ is reserved for the bundle's hashed files, which are cached for a year; move these files elsewhere in public/");
}
const dope = {
  configFile: false,
  root: web,
  base: "/",
  appType: "mpa",
  publicDir: fs.existsSync(publicDir) ? publicDir : false,
  clearScreen: false,
  plugins,
  build: {
    outDir: path.join(web, "dist"),
    emptyOutDir: true,
    assetsDir: "assets",
    rollupOptions: { input },
  },
  server: {
    host: "127.0.0.1",
    port: Number(portArg),
    strictPort: true,
    watch: { ignored: [path.join(web, "dist", "**")] },
  },
};
const config = vite.mergeConfig(user, dope);
// mergeConfig concatenates arrays; dope's pages replace any input the
// config file set.
config.build.rollupOptions.input = input;

if (mode === "build") {
  await vite.build(config);
} else if (mode === "dev") {
  const server = await vite.createServer(config);
  await server.listen();
  const stop = async () => {
    await server.close();
    process.exit(0);
  };
  process.on("SIGTERM", stop);
  process.on("SIGINT", stop);
} else {
  fail(`unknown mode ${mode}`);
}

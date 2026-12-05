// Written by `dope` into web/node_modules/.dope/. DO NOT EDIT.
//
// The modules a JavaScript or TypeScript source imports: the specifiers of
// static imports and re-exports (`import x from "m"`, `import "m"`,
// `export * from "m"`), dynamic imports (`import("m")`), and require calls
// (`require("m")`). Comments are skipped, and so are strings that aren't
// specifiers, such as a plugin's name in a log message.
//
// It is a scanner, not a parser: it tracks comments, strings, template
// literals, and regular expression literals well enough for a config file.
export function importedModules(source) {
  const found = new Set();
  // Significant tokens so far: words, punctuation, and strings, which is
  // all a specifier's context needs.
  const tokens = [];
  const isWord = (c) => /[\p{ID_Continue}$]/u.test(c);
  // A slash starts a regular expression where an expression can begin:
  // at the start, after punctuation other than a closing bracket, or after
  // a keyword such as return.
  const regexAllowed = () => {
    const last = tokens[tokens.length - 1];
    if (!last) return true;
    if (last.kind === "punct") return !")]}".includes(last.text);
    if (last.kind === "word") return ["return", "typeof", "case", "do", "else", "in", "of", "new", "delete", "void", "throw", "yield", "await"].includes(last.text);
    return false;
  };
  // Whether the statement ending in `from` is `import type ...` or
  // `export type ...`, or a named list with only `type` specifiers.
  // (`import type from "m"` imports a default export named type.)
  const typeOnly = () => {
    for (let k = tokens.length - 2; k >= 0; k--) {
      const t = tokens[k];
      if (t.kind === "punct" && t.text === ";") return false;
      if (t.kind === "word" && (t.text === "import" || t.text === "export")) {
        const next = tokens[k + 1];
        const after = tokens[k + 2];
        if (next?.kind === "word" && next.text === "type") {
          return !(after?.kind === "word" && after.text === "from") && !(after?.kind === "punct" && after.text === ",");
        }
        // A named list without a default import can also contain only
        // type specifiers. `type` and `type as alias` are runtime names.
        if (next?.kind !== "punct" || next.text !== "{") return false;
        const end = tokens.length - 2;
        if (tokens[end].kind !== "punct" || tokens[end].text !== "}") return false;
        let any = false;
        for (let start = k + 2; start < end;) {
          let stop = start;
          while (stop < end && !(tokens[stop].kind === "punct" && tokens[stop].text === ",")) stop++;
          const spec = tokens.slice(start, stop);
          if (spec[0]?.kind !== "word" || spec[0].text !== "type" || !(spec.length === 2 || spec.length === 4 && spec[2].text === "as")) return false;
          any = true;
          start = stop + 1;
        }
        return any;
      }
    }
    return false;
  };
  const specifier = (value) => {
    // import "m" / ... from "m"
    const before = tokens[tokens.length - 1];
    if (before?.kind === "word" && (before.text === "from" || before.text === "import")) {
      const prior = tokens[tokens.length - 2];
      if (prior?.kind === "punct" && prior.text === ".") return;
      if (before.text === "from" && typeOnly()) return;
      found.add(value);
      return;
    }
    // import("m") / require("m")
    if (before?.kind === "punct" && before.text === "(") {
      const callee = tokens[tokens.length - 2];
      const prior = tokens[tokens.length - 3];
      if (callee?.kind === "word" && (callee.text === "import" || callee.text === "require") && !(prior?.kind === "punct" && prior.text === ".")) {
        found.add(value);
      }
    }
  };

  let i = 0;
  const n = source.length;
  // Open template literals' ${ depth, to resume the literal at its }.
  const templates = [];
  let braces = 0;
  const readTemplate = () => {
    // From just after a backtick or a closing } of ${...}, to the end of
    // the literal or the next ${.
    while (i < n) {
      const c = source[i];
      if (c === "\\") {
        i += 2;
      } else if (c === "`") {
        i++;
        tokens.push({ kind: "string", text: "" });
        return;
      } else if (c === "$" && source[i + 1] === "{") {
        i += 2;
        templates.push(braces);
        braces++;
        tokens.push({ kind: "punct", text: "${" });
        return;
      } else {
        i++;
      }
    }
  };
  while (i < n) {
    const c = source[i];
    if (c === "/" && source[i + 1] === "/") {
      while (i < n && source[i] !== "\n") i++;
    } else if (c === "/" && source[i + 1] === "*") {
      const end = source.indexOf("*/", i + 2);
      i = end < 0 ? n : end + 2;
    } else if (c === '"' || c === "'") {
      let value = "";
      i++;
      while (i < n && source[i] !== c && source[i] !== "\n") {
        if (source[i] === "\\") {
          value += source[i + 1] ?? "";
          i += 2;
        } else {
          value += source[i++];
        }
      }
      i++;
      specifier(value);
      tokens.push({ kind: "string", text: value });
    } else if (c === "`") {
      i++;
      readTemplate();
    } else if (c === "/" && regexAllowed()) {
      i++;
      let inClass = false;
      while (i < n && source[i] !== "\n") {
        const r = source[i];
        if (r === "\\") {
          i += 2;
          continue;
        }
        i++;
        if (r === "[") inClass = true;
        else if (r === "]") inClass = false;
        else if (r === "/" && !inClass) break;
      }
      while (i < n && isWord(source[i])) i++;
      tokens.push({ kind: "regex", text: "" });
    } else if (/\s/.test(c)) {
      i++;
    } else if (isWord(c)) {
      const start = i;
      while (i < n && isWord(source[i])) i++;
      tokens.push({ kind: "word", text: source.slice(start, i) });
    } else {
      i++;
      if (c === "{") {
        braces++;
      } else if (c === "}") {
        braces--;
        if (templates.length > 0 && templates[templates.length - 1] === braces) {
          templates.pop();
          readTemplate();
          continue;
        }
      }
      tokens.push({ kind: "punct", text: c });
    }
  }
  return found;
}

// Whether a source imports a package, or a module inside it.
export function importsPackage(source, name) {
  for (const module of importedModules(source)) {
    if (module === name || module.startsWith(name + "/")) return true;
  }
  return false;
}

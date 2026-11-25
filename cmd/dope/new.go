package main

import (
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/akonwi/ard/compiler/diagnostics"
	"github.com/akonwi/ard/compiler/parse"
	ardversion "github.com/akonwi/ard/compiler/version"
	"github.com/akonwi/dope"
	toml "github.com/pelletier/go-toml/v2"
)

// The app `dope new` writes. Files are copied with "__APP__" replaced by the
// package name; "gitignore" becomes ".gitignore" (go:embed skips dotfiles).
//
//go:embed templates/app
var appTemplate embed.FS

const (
	templateRoot = "templates/app"
	appToken     = "__APP__"
	// dopeSource is where `ard add` fetches the dope library from.
	dopeSource = "github.com/akonwi/dope"
)

type newOptions struct {
	dir   string
	name  string
	local string // path to a dope checkout, used as a path dependency
	noGit bool
}

const newUsage = "usage: dope new <dir> [--name NAME] [--local DOPE-DIR] [--no-git]"

func parseNewOptions(args []string) (newOptions, error) {
	var opts newOptions
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--name" || arg == "--local":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s needs a value\n%s", arg, newUsage)
			}
			i++
			if arg == "--name" {
				opts.name = args[i]
			} else {
				opts.local = args[i]
			}
		case arg == "--no-git":
			opts.noGit = true
		case opts.dir == "" && arg != "" && arg[0] != '-':
			opts.dir = arg
		default:
			return opts, fmt.Errorf("unexpected argument %q\n%s", arg, newUsage)
		}
	}
	if opts.dir == "" {
		return opts, errors.New(newUsage)
	}
	return opts, nil
}

var packageNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// packageName is the Ard package name for an app: --name when given,
// otherwise the directory's name with '-' as '_'.
func packageName(dir, override string) (string, error) {
	name := override
	if name == "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		name = strings.ReplaceAll(filepath.Base(abs), "-", "_")
	}
	switch {
	case !packageNamePattern.MatchString(name) || !parse.IsValidIdentifier(name):
		return "", fmt.Errorf("%q is not a valid package name (lowercase letters, digits and '_', starting with a letter, not an Ard keyword); pass --name", name)
	case name == "dope" || name == "dram" || name == "ard":
		return "", fmt.Errorf("the package can't be named %q: the app imports a package of that name; pass --name", name)
	}
	return name, nil
}

// checkTarget refuses a directory that exists and isn't empty. It reports
// whether the directory already exists.
func checkTarget(dir string) (bool, error) {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return true, fmt.Errorf("%s already exists and is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	if len(entries) > 0 {
		return true, fmt.Errorf("%s already exists and is not empty", dir)
	}
	return true, nil
}

// libraryManifest is the part of a dope ard.toml that `dope new` reads.
type libraryManifest struct {
	Ard          string `toml:"ard"`
	Dependencies map[string]struct {
		Git    string `toml:"git"`
		Commit string `toml:"commit"`
		Tag    string `toml:"tag"`
		Path   string `toml:"path"`
	} `toml:"dependencies"`
}

// dramSpec is the `ard add` argument for the Dram that dope's ard.toml pins.
// Apps must use the same Git source and commit: generated code and dope's
// API share dram::App.
func dramSpec(manifest []byte) (string, error) {
	var m libraryManifest
	if err := toml.Unmarshal(manifest, &m); err != nil {
		return "", fmt.Errorf("dope's ard.toml: %w", err)
	}
	dram, ok := m.Dependencies["dram"]
	if !ok {
		return "", errors.New("dope's ard.toml has no dram dependency")
	}
	ref := dram.Commit
	if ref == "" {
		ref = dram.Tag
	}
	if dram.Git == "" || ref == "" {
		return "", errors.New("dope's ard.toml must pin dram to a Git commit or tag")
	}
	return dram.Git + "@" + ref, nil
}

// renderTemplate writes the app template into dir.
func renderTemplate(dir, name string) error {
	return fs.WalkDir(appTemplate, templateRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, templateRoot), "/")
		if rel == "" {
			return nil
		}
		if path.Base(rel) == "gitignore" {
			rel = path.Join(path.Dir(rel), ".gitignore")
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		src, err := appTemplate.ReadFile(p)
		if err != nil {
			return err
		}
		content := strings.ReplaceAll(string(src), appToken, name)
		if path.Ext(rel) == ".ard" {
			// Imports sort by name, so where the app's own land depends on it.
			content = formatArd(content, rel)
		}
		return os.WriteFile(target, []byte(content), 0o644)
	})
}

// appManifest is the app's initial ard.toml; `ard add` adds the Git
// dependencies. local, when set, is the dope dependency's path.
func appManifest(name, ard, local string) string {
	s := fmt.Sprintf("name = %q\nard = %q\n", name, ard)
	if local != "" {
		return s + fmt.Sprintf("\n[dependencies]\ndope = { path = %q }\n", filepath.ToSlash(local))
	}
	return s + "\n[dependencies]\n"
}

// scaffold creates an app in opts.dir: template files, ard.toml with dope
// and Dram locked through `ard add`, gen/, and a Git repository.
func scaffold(opts newOptions, out io.Writer) (err error) {
	name, err := packageName(opts.dir, opts.name)
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(opts.dir)
	if err != nil {
		return err
	}
	existed, err := checkTarget(dir)
	if err != nil {
		return err
	}

	// Dram and the Ard requirement come from the dope library the app uses:
	// this CLI's own, or the --local checkout (whose version must match this
	// CLI's).
	manifest := dope.Manifest
	localDep := ""
	if opts.local != "" {
		local, err := filepath.Abs(opts.local)
		if err != nil {
			return err
		}
		if manifest, err = os.ReadFile(filepath.Join(local, "ard.toml")); err != nil {
			return fmt.Errorf("--local %s is not a dope checkout: %w", opts.local, err)
		}
		if err := checkDopeLibrary(local); err != nil {
			return err
		}
		// Written as given: absolute stays absolute, relative becomes
		// relative to the app.
		localDep = local
		if !filepath.IsAbs(opts.local) {
			if rel, err := filepath.Rel(dir, local); err == nil {
				localDep = rel
			}
		}
	}
	dram, err := dramSpec(manifest)
	if err != nil {
		return err
	}
	ardRequirement, err := parseArdConstraint(manifest)
	if err != nil {
		return err
	}
	var lib libraryManifest
	if err := toml.Unmarshal(manifest, &lib); err != nil {
		return fmt.Errorf("dope's ard.toml: %w", err)
	}
	ard := ardBinary()
	if err := checkArd(ard); err != nil {
		return err
	}
	if opts.local != "" {
		if err := checkArdAgainst(ard, ardRequirement); err != nil {
			return err
		}
	}

	// The app is built in a private sibling directory (same depth, so
	// relative paths hold) and renamed into place only once complete. A
	// failure removes just that directory; dir itself is never cleared.
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".dope-new-"+name+"-")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(stage)
		}
	}()
	mode := os.FileMode(0o755)
	if existed {
		if info, err := os.Stat(dir); err == nil {
			mode = info.Mode().Perm()
		}
	}
	if err := os.Chmod(stage, mode); err != nil {
		return err
	}

	if err := renderTemplate(stage, name); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "ard.toml"), []byte(appManifest(name, lib.Ard, localDep)), 0o644); err != nil {
		return err
	}

	var adds []string
	if localDep == "" {
		adds = append(adds, dopeSource+"@v"+dopeVersion)
	}
	adds = append(adds, dram)
	for _, spec := range adds {
		fmt.Fprintf(out, "dope new: ard add %s\n", spec)
		cmd := exec.Command(ard, "add", spec)
		cmd.Dir = stage
		cmd.Stdout = out
		cmd.Stderr = out
		if err := cmd.Run(); err != nil {
			hint := ""
			if localDep == "" && strings.HasPrefix(spec, dopeSource) {
				hint = fmt.Sprintf(" (dope v%s must be a tag at %s you can fetch; or pass --local DOPE-DIR)", dopeVersion, dopeSource)
			}
			return diagnostics.AlreadyReported(fmt.Errorf("ard add %s: %w%s", spec, err, hint))
		}
	}

	if err := tidyManifest(filepath.Join(stage, "ard.toml")); err != nil {
		return err
	}

	a, err := findApp(stage)
	if err != nil {
		return err
	}
	if err := checkDope(a.Dir); err != nil {
		return err
	}
	if _, err := generate(a, out); err != nil {
		return err
	}

	// os.Rename won't replace a directory. os.Remove only removes an empty
	// one, so a dir that gained files meanwhile is left alone.
	if existed {
		if err := os.Remove(dir); err != nil {
			return fmt.Errorf("%s changed while the app was being created: %w", opts.dir, err)
		}
	}
	if err := os.Rename(stage, dir); err != nil {
		if existed {
			os.Mkdir(dir, mode)
		}
		return fmt.Errorf("%s changed while the app was being created: %w", opts.dir, err)
	}

	if !opts.noGit {
		initGit(dir, out)
	}

	rel := opts.dir
	fmt.Fprintf(out, "\ndope new: created %s (package %s)\n\n  cd %s\n  dope dev\n\n", dir, name, rel)
	return nil
}

// tidyManifest drops the blank lines `ard add` leaves in [dependencies] and
// ends the file with a newline. The entries are unchanged, so ard.lock still
// matches.
func tidyManifest(file string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var lines []string
	inDeps := false
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inDeps = trimmed == "[dependencies]"
		} else if inDeps && trimmed == "" {
			continue
		}
		lines = append(lines, line)
	}
	return os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// checkArdAgainst is checkArd for another dope library's constraint (a
// --local checkout's).
func checkArdAgainst(ard string, c ardversion.Constraint) error {
	path, err := exec.LookPath(ard)
	if err != nil {
		return err
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		return fmt.Errorf("%s version: %w", path, err)
	}
	reported := strings.TrimSpace(string(out))
	if reported == "dev" {
		return nil
	}
	v, err := ardversion.ParseSemver(reported)
	if err != nil {
		return fmt.Errorf("could not read the Ard version from `%s version` (%q)", path, reported)
	}
	if !c.Check(v) {
		return fmt.Errorf("the --local dope needs Ard %s, but %s is %s", c, path, reported)
	}
	return nil
}

// initGit makes dir a Git repository unless git is missing or dir is
// already inside one.
func initGit(dir string, out io.Writer) {
	git, err := exec.LookPath("git")
	if err != nil {
		return
	}
	inside := exec.Command(git, "rev-parse", "--is-inside-work-tree")
	inside.Dir = dir
	if res, err := inside.Output(); err == nil && strings.TrimSpace(string(res)) == "true" {
		return
	}
	cmd := exec.Command(git, "init", "--quiet")
	cmd.Dir = dir
	if res, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(out, "dope new: git init failed (skipped): %s\n", strings.TrimSpace(string(res)))
	}
}

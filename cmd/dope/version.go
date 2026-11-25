package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/akonwi/ard/compiler/checker"
	ardversion "github.com/akonwi/ard/compiler/version"
	"github.com/akonwi/dope"
	toml "github.com/pelletier/go-toml/v2"
)

// The dope library and this CLI share one version, defined in the library's
// version.ard. The Ard version they need is the library's ard.toml `ard`
// constraint. Both files are embedded from the dope module, so neither value
// is repeated here.
var (
	dopeVersion   = mustParse(parseDopeVersion(dope.VersionArd))
	ardConstraint = mustParse(parseArdConstraint(dope.Manifest))
)

func mustParse[T any](value T, err error) T {
	if err != nil {
		panic("dope: " + err.Error())
	}
	return value
}

var versionPattern = regexp.MustCompile(`(?m)^let\s+current(?:\s*:\s*Str)?\s*=\s*"([^"\\]*)"\s*$`)

// parseDopeVersion reads `let current = "X.Y.Z"` from a version.ard.
func parseDopeVersion(src []byte) (string, error) {
	match := versionPattern.FindSubmatch(src)
	if match == nil {
		return "", errors.New(`version.ard has no let current = "X.Y.Z"`)
	}
	v := string(match[1])
	if _, err := ardversion.ParseSemver(v); err != nil || strings.HasPrefix(v, "v") {
		return "", fmt.Errorf("version.ard: %q is not a MAJOR.MINOR.PATCH version", v)
	}
	return v, nil
}

// parseArdConstraint reads the `ard` constraint from an ard.toml.
func parseArdConstraint(src []byte) (ardversion.Constraint, error) {
	var manifest struct {
		Ard string `toml:"ard"`
	}
	if err := toml.Unmarshal(src, &manifest); err != nil {
		return ardversion.Constraint{}, fmt.Errorf("ard.toml: %w", err)
	}
	c, err := ardversion.ParseConstraint(manifest.Ard)
	if err != nil {
		return ardversion.Constraint{}, fmt.Errorf("ard.toml: ard: %w", err)
	}
	return c, nil
}

func ardBinary() string {
	if ard := os.Getenv("DOPE_ARD"); ard != "" {
		return ard
	}
	return "ard"
}

// checkArd refuses an installed Ard that doesn't satisfy dope's constraint.
// Like Ard's own check, a "dev" build (no release version) is accepted.
func checkArd(ard string) error {
	path, err := exec.LookPath(ard)
	if err != nil {
		return fmt.Errorf("dope %s needs Ard %s, but %q was not found; install Ard or set DOPE_ARD", dopeVersion, ardConstraint, ard)
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		return fmt.Errorf("%s version: %w", path, err)
	}
	return checkArdVersion(strings.TrimSpace(string(out)), path)
}

func checkArdVersion(reported, path string) error {
	if reported == "dev" {
		return nil
	}
	v, err := ardversion.ParseSemver(reported)
	if err != nil {
		return fmt.Errorf("could not read the Ard version from `%s version` (%q)", path, reported)
	}
	if !ardConstraint.Check(v) {
		return fmt.Errorf("dope %s needs Ard %s, but %s is %s; upgrade Ard (or point DOPE_ARD at a newer one)", dopeVersion, ardConstraint, path, reported)
	}
	return nil
}

// checkDope refuses an app whose dope library (direct or transitive, path
// or Git dependency) is not the same version as this CLI.
func checkDope(dir string) error {
	resolver, err := checker.NewModuleResolverWithOptions(dir, checker.BuildOptions{})
	if err != nil {
		return err
	}
	project := resolver.GetProjectInfo()
	var roots []string
	for id, pkg := range project.Packages {
		if id != project.RootPackageID && pkg.Name == "dope" {
			roots = append(roots, pkg.RootPath)
		}
	}
	sort.Strings(roots)
	for _, root := range roots {
		if err := checkDopeLibrary(root); err != nil {
			return err
		}
	}
	return nil
}

func checkDopeLibrary(root string) error {
	src, err := os.ReadFile(filepath.Join(root, "version.ard"))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the app's dope library (%s) has no version.ard, so it predates dope %s; use the dope library and CLI from the same release", root, dopeVersion)
	}
	if err != nil {
		return err
	}
	v, err := parseDopeVersion(src)
	if err != nil {
		return fmt.Errorf("the app's dope library (%s): %w", root, err)
	}
	if v != dopeVersion {
		return fmt.Errorf("this dope CLI is %s, but the app's dope library (%s) is %s; use the dope library and CLI from the same release", dopeVersion, root, v)
	}
	return nil
}

func printVersion() {
	fmt.Printf("dope %s (needs Ard %s)\n", dopeVersion, ardConstraint)
}

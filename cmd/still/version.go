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
	"github.com/akonwi/still"
	toml "github.com/pelletier/go-toml/v2"
)

// The still library and this CLI share one version, defined in the library's
// version.ard. The Ard version they need is the library's ard.toml `ard`
// constraint. Both files are embedded from the still module, so neither value
// is repeated here.
var (
	stillVersion  = mustParse(parseStillVersion(still.VersionArd))
	ardConstraint = mustParse(parseArdConstraint(still.Manifest))
)

func mustParse[T any](value T, err error) T {
	if err != nil {
		panic("still: " + err.Error())
	}
	return value
}

var versionPattern = regexp.MustCompile(`(?m)^let\s+current(?:\s*:\s*Str)?\s*=\s*"([^"\\]*)"\s*$`)

// parseStillVersion reads `let current = "X.Y.Z"` from a version.ard.
func parseStillVersion(src []byte) (string, error) {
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
	if ard := os.Getenv("STILL_ARD"); ard != "" {
		return ard
	}
	return "ard"
}

// checkArd refuses an installed Ard that doesn't satisfy still's constraint.
// Like Ard's own check, a "dev" build (no release version) is accepted.
func checkArd(ard string) error {
	path, err := exec.LookPath(ard)
	if err != nil {
		return fmt.Errorf("still %s needs Ard %s, but %q was not found; install Ard or set STILL_ARD", stillVersion, ardConstraint, ard)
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
		return fmt.Errorf("still %s needs Ard %s, but %s is %s; upgrade Ard (or point STILL_ARD at a newer one)", stillVersion, ardConstraint, path, reported)
	}
	return nil
}

// checkStill refuses an app whose still library (direct or transitive, path
// or Git dependency) is not the same version as this CLI.
func checkStill(dir string) error {
	resolver, err := checker.NewModuleResolverWithOptions(dir, checker.BuildOptions{})
	if err != nil {
		return err
	}
	project := resolver.GetProjectInfo()
	var roots []string
	for id, pkg := range project.Packages {
		if id != project.RootPackageID && pkg.Name == "still" {
			roots = append(roots, pkg.RootPath)
		}
	}
	sort.Strings(roots)
	for _, root := range roots {
		if err := checkStillLibrary(root); err != nil {
			return err
		}
	}
	return nil
}

func checkStillLibrary(root string) error {
	src, err := os.ReadFile(filepath.Join(root, "version.ard"))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the app's still library (%s) has no version.ard, so it predates still %s; use the still library and CLI from the same release", root, stillVersion)
	}
	if err != nil {
		return err
	}
	v, err := parseStillVersion(src)
	if err != nil {
		return fmt.Errorf("the app's still library (%s): %w", root, err)
	}
	if v != stillVersion {
		return fmt.Errorf("this still CLI is %s, but the app's still library (%s) is %s; use the still library and CLI from the same release", stillVersion, root, v)
	}
	return nil
}

func printVersion() {
	fmt.Printf("still %s (needs Ard %s)\n", stillVersion, ardConstraint)
}

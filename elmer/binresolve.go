// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// resolveBinary resolves a vendored solver binary shared by gmshrun.go (OBK_GMSH_BIN) and
// solve.go (OBK_ELMER_BIN). Resolution order: env override (direct file or directory
// containing the binary) -> vendored build path relative to this package's source tree ->
// defaultPath relative to process cwd -> first matching binary on $PATH. Every returned
// path is absolutized and honors Windows .exe suffixes.
func resolveBinary(env, defaultPath, name string) (string, error) {
	if v := os.Getenv(env); v != "" {
		return resolveFromEnv(env, v, name)
	}
	if p, ok := resolveDefaultBinary(defaultPath); ok {
		return p, nil
	}
	if p, err := exec.LookPath(executableName(name)); err == nil {
		return p, nil
	}
	return "", fmt.Errorf(
		"%s binary not found: set %s, build it (make build-solvers), or install %s on PATH",
		name, env, name)
}

func resolveDefaultBinary(defaultPath string) (string, bool) {
	for _, candidate := range defaultBinaryCandidates(defaultPath) {
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			return absPath(candidate), true
		}
	}
	return "", false
}

func defaultBinaryCandidates(defaultPath string) []string {
	var out []string
	if _, file, _, ok := runtime.Caller(0); ok {
		pkgRel := filepath.Join(filepath.Dir(file), defaultPath)
		out = append(out, executableName(pkgRel), pkgRel)
	}
	out = append(out, executableName(defaultPath), defaultPath)
	return out
}

// resolveFromEnv interprets an env override as either a direct path to the binary or a
// directory holding it, erroring with the offending env value when neither resolves.
func resolveFromEnv(env, value, name string) (string, error) {
	if fi, err := os.Stat(value); err == nil && !fi.IsDir() {
		return absPath(value), nil
	}
	for _, cand := range []string{filepath.Join(value, executableName(name)), filepath.Join(value, name)} {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return absPath(cand), nil
		}
	}
	return "", fmt.Errorf("%s=%q does not hold the %s binary (expected a direct path or a directory containing it)", env, value, name)
}

func executableName(path string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(path), ".exe") {
		return path + ".exe"
	}
	return path
}

func absPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

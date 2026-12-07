// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	elmerDefaultPath     = "../vendor-src/elmer/install/bin/ElmerSolver"
	startInfoName        = "ELMERSOLVER_STARTINFO"
	deckName             = "case.sif"
	defaultSolverTimeout = 10 * time.Minute
)

func resolveElmerBin() (string, error) {
	return resolveBinary("OBK_ELMER_BIN", elmerDefaultPath, "ElmerSolver")
}

// runElmerSolver writes ELMERSOLVER_STARTINFO into dir and executes ElmerSolver with the
// default timeout, returning combined stdout+stderr.
func runElmerSolver(dir string) (string, error) {
	return runElmerSolverContext(context.Background(), dir, defaultSolverTimeout, nil)
}

// runElmerSolverContext runs ElmerSolver under ctx/timeout, optionally streaming each
// output line to onLine as it arrives.
func runElmerSolverContext(ctx context.Context, dir string, timeout time.Duration, onLine func(string)) (string, error) {
	bin, err := resolveElmerBin()
	if err != nil {
		return "", err
	}
	if err := writeStartInfo(dir); err != nil {
		return "", err
	}
	runCtx, cancel := withOptionalTimeout(ctx, timeout)
	defer cancel()
	return execElmerCmd(runCtx, bin, dir, onLine)
}

func execElmerCmd(ctx context.Context, bin, dir string, onLine func(string)) (string, error) {
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = dir
	cmd.Env = solverEnvForBin(bin)
	if onLine == nil {
		out, err := cmd.CombinedOutput()
		return string(out), classifyExecErr(ctx, err)
	}
	return runCommandStreaming(ctx, cmd, onLine)
}

func runCommandStreaming(ctx context.Context, cmd *exec.Cmd, onLine func(string)) (string, error) {
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return "", fmt.Errorf("launch ElmerSolver: %w", err)
	}
	var buf bytes.Buffer
	done := make(chan struct{})
	go scanStreamLines(pr, &buf, onLine, done)
	waitErr := cmd.Wait()
	_ = pw.Close()
	<-done
	_ = pr.Close()
	return buf.String(), classifyExecErr(ctx, waitErr)
}

func scanStreamLines(r io.Reader, buf *bytes.Buffer, onLine func(string), done chan struct{}) {
	defer close(done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		buf.WriteString(line)
		buf.WriteByte('\n')
		onLine(line)
	}
}

func withOptionalTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout > 0 {
		return context.WithTimeout(ctx, timeout)
	}
	return ctx, func() {}
}

func classifyExecErr(ctx context.Context, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return fmt.Errorf("ElmerSolver cancelled or timed out: %w", ctx.Err())
	}
	return launchError(err)
}

func launchError(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil
	}
	return fmt.Errorf("launch ElmerSolver: %w", err)
}

func writeStartInfo(dir string) error {
	path := filepath.Join(dir, startInfoName)
	if err := os.WriteFile(path, []byte(deckName+"\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// solverEnvForBin builds a deduplicated subprocess environment for ElmerSolver: it honors
// OBK_ELMER_HOME first, otherwise auto-derives ELMER_HOME from a relocated install prefix
// when <prefix>/share/elmersolver/lib/elements.def exists, and ensures OMP_NUM_THREADS is set.
func solverEnvForBin(bin string) []string {
	env := os.Environ()
	if home := resolveElmerHome(bin); home != "" {
		env = setEnvVar(env, "ELMER_HOME", home)
	}
	if os.Getenv("OMP_NUM_THREADS") == "" {
		env = setEnvVar(env, "OMP_NUM_THREADS", strconv.Itoa(max(1, runtime.NumCPU())))
	}
	return env
}

func resolveElmerHome(bin string) string {
	if home := os.Getenv("OBK_ELMER_HOME"); home != "" {
		return home
	}
	if bin == "" {
		return ""
	}
	prefix := filepath.Dir(filepath.Dir(bin))
	marker := filepath.Join(prefix, "share", "elmersolver", "lib", "elements.def")
	if _, err := os.Stat(marker); err == nil {
		return prefix
	}
	return ""
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+value)
}

// checkSolverOutput inspects ElmerSolver stdout for errors, convergence failure,
// missing completion marker, or missing VTU output.
func checkSolverOutput(stdout, dir string) error {
	if err := checkForErrorLines(stdout); err != nil {
		return err
	}
	if err := checkConvergenceLines(stdout); err != nil {
		return err
	}
	if !strings.Contains(stdout, "ALL DONE") {
		return fmt.Errorf("ElmerSolver did not report ALL DONE; tail:\n%s", lastLines(stdout, 5))
	}
	matches, err := filepath.Glob(filepath.Join(dir, "case*.vtu"))
	if err != nil {
		return fmt.Errorf("glob %s/case*.vtu: %w", dir, err)
	}
	if len(matches) == 0 {
		return fmt.Errorf("no case*.vtu result file found in %s", dir)
	}
	return nil
}

func checkForErrorLines(stdout string) error {
	lines := strings.Split(stdout, "\n")
	for i, line := range lines {
		if isSolverErrorLine(line) {
			end := min(i+3, len(lines))
			return fmt.Errorf("ElmerSolver reported an error:\n%s", strings.Join(lines[i:end], "\n"))
		}
	}
	return nil
}

func isSolverErrorLine(line string) bool {
	return strings.Contains(line, "ERROR::") ||
		strings.Contains(line, "ASSERTION ERROR") ||
		strings.Contains(line, "Load: FATAL:")
}

func checkConvergenceLines(stdout string) error {
	for _, line := range strings.Split(stdout, "\n") {
		lower := strings.ToLower(line)
		if strings.Contains(lower, "did not converge") {
			return fmt.Errorf("ElmerSolver linear/nonlinear iteration failed to converge: %s", strings.TrimSpace(line))
		}
	}
	return nil
}

func lastLines(s string, n int) string {
	raw := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(raw) > n {
		raw = raw[len(raw)-n:]
	}
	return strings.Join(raw, "\n")
}

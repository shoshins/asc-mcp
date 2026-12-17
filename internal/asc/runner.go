// Package asc provides the bounded execution boundary for the App Store Connect CLI.
package asc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Version is the reviewed upstream CLI release.
const Version = "7.19.2"

// DefaultExecutionTimeout and MaxExecutionTimeout bound operator-controlled calls.
const DefaultExecutionTimeout = 45 * time.Second
const MaxExecutionTimeout = 30 * time.Minute
const defaultMaxOutput = 2 << 20

var releaseDigests = map[string]string{
	"linux/amd64":  "d0b6819e246b67f16fc1e4e15fe888711657c4d1536c0892b9258c50a69764c1",
	"linux/arm64":  "ad452243309be0efa2613b34654687c43dc42ec675f20e4a256ec61f148df516",
	"darwin/amd64": "ceabdb0c1d4863a9004a2ac133ad68d80cb6fadd85a3688a7340a2b39cc5d1dd",
	"darwin/arm64": "88d890b5acfc48087aac3b727f4a01f1bcacaa41e2a5f6c1594898abd59a894d",
}

var (
	ErrOutputLimit = errors.New("CLI output limit exceeded")
	ErrInvalidJSON = errors.New("CLI returned invalid JSON")
	ErrUnconfirmed = errors.New("operation requires confirmation")
	// ErrNotDispatched identifies failures before a CLI subprocess was started.
	ErrNotDispatched = errors.New("CLI request was not dispatched")
)

// Config is supplied by the operator, never by an MCP request.
type Config struct {
	Executable     string
	KeyID          string
	IssuerID       string
	PrivateKeyPath string
	ArtifactDir    string
	Timeout        time.Duration
	MaxOutputBytes int
	MaxConcurrent  int
}

// Runner executes a fixed set of operations using an isolated child environment.
type Runner struct {
	config Config
	slots  chan struct{}
}

// ExitError reports a CLI exit code without exposing raw stderr or credentials.
type ExitError struct {
	Code int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("App Store Connect CLI exited with code %d", e.Code)
}

// New validates the executable against the published release digest.
func New(config Config) (*Runner, error) {
	digest, ok := releaseDigests[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return nil, errors.New("unsupported CLI platform")
	}
	return newRunner(config, digest)
}

func newRunner(config Config, digest string) (*Runner, error) {
	if !filepath.IsAbs(config.Executable) || !filepath.IsAbs(config.PrivateKeyPath) {
		return nil, errors.New("executable and key paths must be absolute")
	}
	if config.ArtifactDir != "" {
		if !filepath.IsAbs(config.ArtifactDir) {
			return nil, errors.New("artifact directory must be absolute")
		}
		fd, err := openPrivateDirectory(unix.AT_FDCWD, config.ArtifactDir)
		if err != nil {
			return nil, errors.New("artifact directory must be private and owned by the server UID")
		}
		_ = unix.Close(fd)
	}
	if !keyIDPattern.MatchString(config.KeyID) || !issuerIDPattern.MatchString(config.IssuerID) {
		return nil, errors.New("invalid team API key configuration")
	}
	if config.Timeout == 0 {
		config.Timeout = DefaultExecutionTimeout
	}
	if config.MaxOutputBytes == 0 {
		config.MaxOutputBytes = defaultMaxOutput
	}
	if config.MaxConcurrent == 0 {
		config.MaxConcurrent = 2
	}
	if config.Timeout < 0 || config.Timeout > MaxExecutionTimeout ||
		config.MaxOutputBytes < 1 || config.MaxOutputBytes > 16<<20 ||
		config.MaxConcurrent < 1 || config.MaxConcurrent > 8 {
		return nil, errors.New("invalid execution limits")
	}
	if err := verifyExecutable(config.Executable, digest); err != nil {
		return nil, err
	}
	info, err := os.Stat(config.PrivateKeyPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private key must be a regular file accessible only to its owner")
	}
	return &Runner{config: config, slots: make(chan struct{}, config.MaxConcurrent)}, nil
}

func verifyExecutable(path, digest string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 ||
		info.Mode().Perm()&0022 != 0 {
		return errors.New("CLI must be an executable regular file not writable by group or others")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open CLI executable")
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return errors.New("cannot verify CLI executable")
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), digest) {
		return errors.New("CLI checksum does not match the pinned release")
	}
	return nil
}

// run accepts only arguments constructed by the package's typed operations.
// It intentionally does not expose arbitrary command execution.
func (r *Runner) run(ctx context.Context, args []string, body []byte, readOnly bool) (json.RawMessage, error) {
	data, err := r.runBytes(ctx, args, body, readOnly)
	if err != nil {
		return nil, err
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return json.RawMessage("null"), nil
	}
	if !json.Valid(data) {
		return nil, ErrInvalidJSON
	}
	return json.RawMessage(data), nil
}

// runBytes is used for a fixed set of non-JSON adapters; output and execution
// limits are identical to the JSON path.
func (r *Runner) runBytes(ctx context.Context, args []string, body []byte, readOnly bool) ([]byte, error) {
	return r.runInWorkspace(ctx, args, body, readOnly, false)
}

func (r *Runner) runInWorkspace(ctx context.Context, args []string, body []byte, readOnly, report bool) ([]byte, error) {
	return r.runPrepared(ctx, args, body, readOnly, report, nil)
}

func (r *Runner) runPrepared(ctx context.Context, args []string, body []byte, readOnly, report bool, prepare func(context.Context, string) ([]string, error)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, r.config.Timeout)
	defer cancel()

	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return nil, errors.Join(ErrNotDispatched, ctx.Err())
	}

	home, err := os.MkdirTemp("", "asc-cli-mcp-")
	if err != nil {
		return nil, errors.Join(ErrNotDispatched, errors.New("cannot create isolated CLI directory"))
	}
	defer os.RemoveAll(home)
	if prepare != nil {
		args, err = prepare(ctx, home)
		if err != nil {
			return nil, errors.Join(ErrNotDispatched, err)
		}
	}

	executable := r.config.Executable
	if report {
		executable, err = os.Executable()
		if err != nil {
			return nil, errors.Join(ErrNotDispatched, errors.New("could not locate report worker"))
		}
		args = []string{ReportWorkerArgument}
	}
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir = home
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + home,
		"XDG_CACHE_HOME=" + home,
		"TMPDIR=" + home,
		"ASC_KEY_ID=" + r.config.KeyID,
		"ASC_ISSUER_ID=" + r.config.IssuerID,
		"ASC_KEY_TYPE=team",
		"ASC_PRIVATE_KEY_PATH=" + r.config.PrivateKeyPath,
		"ASC_BYPASS_KEYCHAIN=1",
		"ASC_STRICT_AUTH=true",
		"ASC_TELEMETRY_DISABLED=1",
		"ASC_TIMEOUT=" + r.config.Timeout.String(),
		"ASC_UPLOAD_TIMEOUT=" + r.config.Timeout.String(),
		"DO_NOT_TRACK=1",
	}
	if readOnly {
		cmd.Env = append(cmd.Env, "ASC_READ_ONLY=1")
	}
	if report {
		cmd.Env = append(cmd.Env, "ASC_MCP_REPORT_CLI="+r.config.Executable)
	}
	if body != nil {
		cmd.Stdin = bytes.NewReader(body)
	}

	stdout := &boundedBuffer{limit: r.config.MaxOutputBytes}
	stderr := &boundedBuffer{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()

	// Only a failed process start proves no CLI invocation was dispatched.
	// Errors after a successful start cannot establish remote write state.
	if err != nil && cmd.Process == nil {
		cause := ctx.Err()
		if cause == nil {
			cause = errors.New("could not start App Store Connect CLI")
		}
		return nil, errors.Join(ErrNotDispatched, cause)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if stdout.exceeded || stderr.exceeded {
		return nil, ErrOutputLimit
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, &ExitError{Code: exit.ExitCode()}
		}
		return nil, errors.New("could not execute App Store Connect CLI")
	}
	if report {
		return normalizeReport(home, r.config.MaxOutputBytes)
	}
	if prepare != nil {
		// Strip private workspace paths echoed in upload results.
		quoted, _ := json.Marshal(home)
		return bytes.ReplaceAll(stdout.buf.Bytes(), quoted[1:len(quoted)-1], []byte("[workspace]")), nil
	}
	return stdout.buf.Bytes(), nil
}

type boundedBuffer struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		b.exceeded = true
		return 0, ErrOutputLimit
	}
	return b.buf.Write(p)
}

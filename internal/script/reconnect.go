package script

import (
	"bytes"
	"fmt"
	"path/filepath"
	"text/template"

	"github.com/bisonschweizag/gws-cli/internal/types"

	_ "embed"
)

//go:embed reconnect-win.cmd
var windowsReconnectScript string

//go:embed reconnect-unix.sh
var unixReconnectScript string

// ReconnectOptions controls the optional parts of a generated reconnect script.
type ReconnectOptions struct {
	// ForwardX11 enables trusted X11 forwarding (ssh -Y). On Windows the
	// script also defaults DISPLAY to localhost:0.0 when it is not set.
	ForwardX11 bool
}

func WindowsReconnectSSH(cfg *types.Config, fileName string) (name string, content []byte, err error) {
	return WindowsReconnectSSHWithOptions(ReconnectOptions{})(cfg, fileName)
}

func UnixReconnectSSH(cfg *types.Config, fileName string) (name string, content []byte, err error) {
	return UnixReconnectSSHWithOptions(ReconnectOptions{})(cfg, fileName)
}

// WindowsReconnectSSHWithOptions returns a Windows reconnect script generator
// that applies the given options.
func WindowsReconnectSSHWithOptions(opts ReconnectOptions) func(*types.Config, string) (string, []byte, error) {
	return func(cfg *types.Config, fileName string) (string, []byte, error) {
		return render(windowsReconnectScript, cfg, fileName, "cmd", opts)
	}
}

// UnixReconnectSSHWithOptions returns a bash reconnect script generator that
// applies the given options.
func UnixReconnectSSHWithOptions(opts ReconnectOptions) func(*types.Config, string) (string, []byte, error) {
	return func(cfg *types.Config, fileName string) (string, []byte, error) {
		return render(unixReconnectScript, cfg, fileName, "sh", opts)
	}
}

func render(
	script string,
	cfg *types.Config,
	fileName, fileExt string,
	opts ReconnectOptions,
) (name string, content []byte, err error) {
	return renderNamed(script, cfg, fileName, "gws-ssh-with-reconnect", fileExt, func(ctx *NamedContext) {
		ctx.ForwardX11 = opts.ForwardX11
	})
}

func renderNamed(
	script string,
	cfg *types.Config,
	fileName, filePrefix, fileExt string,
	opts ...func(*NamedContext),
) (name string, content []byte, err error) {
	tmpl, err := template.New("reconnect").Parse(script)
	if err != nil {
		return "", nil, err
	}

	if fileName == "" {
		fileName = fmt.Sprintf("%s-%s.%s", filePrefix, cfg.CurrentContextName, fileExt)
	}

	name = outFileName(fileName)

	namedCtx := &NamedContext{Name: cfg.CurrentContextName, FileName: name, Context: *cfg.CurrentContext()}
	for _, opt := range opts {
		opt(namedCtx)
	}

	var buf bytes.Buffer
	err = tmpl.Execute(&buf, namedCtx)
	if err != nil {
		return "", nil, err
	}

	return name, buf.Bytes(), nil
}

func outFileName(name string) string {
	if name == "" {
		return ""
	}
	return filepath.Base(name)
}

type NamedContext struct {
	types.Context
	Name         string
	FileName     string
	ForwardAgent bool
	ForwardX11   bool
}

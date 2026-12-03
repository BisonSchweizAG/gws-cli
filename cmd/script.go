package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/bisonschweizag/gws-cli/internal/log"
	"github.com/bisonschweizag/gws-cli/internal/script"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

// scriptsCmd represents the generate scripts command.
var (
	scriptsCmd = &cobra.Command{
		Use:   "scripts",
		Short: "Generate complementary scripts",
	}
	flagOutput          string
	flagSaveToDefault   bool
	flagUpdateSSHConfig bool
	flagForwardAgent    bool
	flagForwardX11      bool
	flagSSHConfigName   string
	flagUseSSHConfig    bool
)

func init() {
	rootCmd.AddCommand(scriptsCmd)
	scriptsCmd.PersistentFlags().StringVarP(&flagOutput, "output", "o", "", "Output file (default stdout)")
	scriptsCmd.PersistentFlags().
		BoolVarP(&flagSaveToDefault, "save", "s", false, "Save the script to the default config location")
	scriptsCmd.PersistentFlags().
		BoolVarP(&flagForwardX11, "forward-x11", "x", false,
			"Enable trusted X11 forwarding, so GUI apps on the workstation open on a local X server")
	for _, c := range []*cobra.Command{scriptsWinReconnectCmd, scriptsUnixReconnectCmd} {
		c.Flags().BoolVarP(&flagUseSSHConfig, "use-ssh-config", "c", false,
			"Connect through the ssh config host (see \"gws scripts ssh-config\") instead of user, host and port")
		c.Flags().StringVarP(&flagSSHConfigName, "name", "n", "",
			"Host of the ssh config entry used with --use-ssh-config (default: context name)")
		scriptsCmd.AddCommand(c)
	}
	scriptsSSHConfigCmd.Flags().
		BoolVarP(&flagUpdateSSHConfig, "update-ssh-config", "u", false,
			"Add the \""+script.SSHConfigIncludeDirective+"\" directive to ~/.ssh/config if it is missing")
	scriptsSSHConfigCmd.Flags().
		BoolVarP(&flagForwardAgent, "forward-agent", "a", false,
			"Add the \"ForwardAgent yes\" directive to the generated ssh config")
	scriptsSSHConfigCmd.Flags().
		StringVarP(&flagSSHConfigName, "name", "n", "",
			"Name of the generated ssh config host (default: context name)")
	scriptsCmd.AddCommand(scriptsSSHConfigCmd)
}

func runReconnectScript(
	cmd *cobra.Command,
	args []string,
	generate func(*types.Config, string) (string, []byte, error),
	logMsg string,
	perm os.FileMode,
	saveDir func() (string, error),
) error {
	if flagOutput == "" || flagSaveToDefault {
		log.SetLogger(log.Null)
	}
	cfg, err := readConfig(args...)
	if err != nil {
		return err
	}

	name, s, err := generate(cfg, flagOutput)
	if err != nil {
		return err
	}

	outputPath := flagOutput
	if flagSaveToDefault {
		dir, err := saveDir()
		if err != nil {
			return err
		}
		outputPath = filepath.Join(dir, name)
	}

	if outputPath != "" {
		cmd.Printf(logMsg, cfg.CurrentContextName, outputPath)
		return os.WriteFile(outputPath, s, perm)
	}
	_, _ = cmd.OutOrStdout().Write(s)

	return nil
}

// handleSSHConfigInclude warns when ~/.ssh/config does not include the
// config.d directory. The main ssh config is only modified when the
// --update-ssh-config flag is set.
func handleSSHConfigInclude(cmd *cobra.Command) error {
	if flagUpdateSSHConfig {
		sshConfigPath, added, err := script.AddSSHConfigInclude()
		if err != nil {
			return err
		}
		if added {
			cmd.Printf("🔧 Added %q to %s\n", script.SSHConfigIncludeDirective, sshConfigPath)
		}

		return nil
	}

	sshConfigPath, present, err := script.HasSSHConfigInclude()
	if err != nil {
		return err
	}
	if !present {
		cmd.PrintErrf(
			"🚨 %s does not include %q, generated snippets are ignored by ssh. Run with --update-ssh-config to add it.\n",
			sshConfigPath,
			script.SSHConfigIncludeDirective,
		)
	}

	return nil
}

// warnMissingDisplay hints that Windows OpenSSH only forwards X11 when DISPLAY
// is set. An ssh config cannot set it, unlike the reconnect script.
func warnMissingDisplay(cmd *cobra.Command) {
	if !flagForwardX11 || runtime.GOOS != "windows" || os.Getenv("DISPLAY") != "" {
		return
	}
	cmd.PrintErrln("🚨 DISPLAY is not set: ssh forwards X11 only with a local X server (e.g. VcXsrv or X410) " +
		"and DISPLAY pointing to it. Run \"setx DISPLAY localhost:0.0\" and open a new terminal.")
}

// reconnectOptions builds the reconnect script options from the flags.
func reconnectOptions(cmd *cobra.Command) (script.ReconnectOptions, error) {
	if cmd.Flags().Changed("name") && !flagUseSSHConfig {
		return script.ReconnectOptions{}, errors.New("--name requires --use-ssh-config")
	}

	return script.ReconnectOptions{
		ForwardX11:    flagForwardX11,
		UseSSHConfig:  flagUseSSHConfig,
		SSHConfigHost: flagSSHConfigName,
	}, nil
}

func defaultConfigDir() (string, error) {
	_, configDir, _ := types.DefaultConfigPaths()
	return configDir, nil
}

// scriptsWinReconnectCmd represents the start command.
var scriptsWinReconnectCmd = &cobra.Command{
	Use:   "win-reconnect-ssh",
	Short: "Generate Windows ssh reconnect script",
	RunE: func(cmd *cobra.Command, args []string) error {
		opts, err := reconnectOptions(cmd)
		if err != nil {
			return err
		}

		return runReconnectScript(
			cmd,
			args,
			script.WindowsReconnectSSHWithOptions(opts),
			"💾 Writing SSH reconnect script for context %q on Windows to %s\n",
			0o644,
			defaultConfigDir,
		)
	},
}

// scriptsUnixReconnectCmd represents the start command.
var scriptsUnixReconnectCmd = &cobra.Command{
	Use:   "bash-reconnect-ssh",
	Short: "Generate bash ssh reconnect script",
	RunE: func(cmd *cobra.Command, args []string) error {
		opts, err := reconnectOptions(cmd)
		if err != nil {
			return err
		}

		return runReconnectScript(
			cmd,
			args,
			script.UnixReconnectSSHWithOptions(opts),
			"💾 Writing SSH bash reconnect script for context %q to %s\n",
			0o755,
			defaultConfigDir,
		)
	},
}

var scriptsSSHConfigCmd = &cobra.Command{
	Use:   "ssh-config",
	Short: "Generate SSH config for the current workstation",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := handleSSHConfigInclude(cmd); err != nil {
			return err
		}

		warnMissingDisplay(cmd)

		return runReconnectScript(
			cmd,
			args,
			script.SSHConfigWithOptions(script.SSHConfigOptions{
				ForwardAgent: flagForwardAgent,
				ForwardX11:   flagForwardX11,
				HostName:     flagSSHConfigName,
			}),
			"💾 Writing SSH config for context %q to %s\n",
			0o600,
			script.SSHConfigDir,
		)
	},
}

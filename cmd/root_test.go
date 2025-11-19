package cmd

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewRootCmd(t *testing.T) {
	viper.Reset()

	cmd := NewRootCmd()

	// Test command is created
	require.NotNil(t, cmd)
	assert.Equal(t, "lambda", cmd.Name())

	// Test subcommands exist
	invokeCmd := cmd.Commands()
	require.Len(t, invokeCmd, 1)
	assert.Equal(t, "invoke", invokeCmd[0].Name())
}

func TestNewRootCmdStructure(t *testing.T) {
	viper.Reset()

	cmd := NewRootCmd()

	// Test command metadata
	assert.NotEmpty(t, cmd.Use)
	assert.NotEmpty(t, cmd.Short)
	assert.NotEmpty(t, cmd.Long)

	// Test RunE is set for default command behavior
	assert.NotNil(t, cmd.RunE)

	// Test error handling flags
	assert.True(t, cmd.SilenceUsage)
	assert.True(t, cmd.SilenceErrors)
}

func TestRootCmdPersistentFlags(t *testing.T) {
	viper.Reset()

	cmd := NewRootCmd()

	// Test all persistent flags exist on root command
	tests := []struct {
		name         string
		defaultValue string // Cobra stores all defaults as strings
	}{
		{"payload", ""},
		{"stdin", "false"},
		{"async", "false"},
		{"timeout", "5m0s"},
		{"jq", ""},
		{"role-arn", ""},
		{"role-session-name", "lambda-cli"},
		{"verbosity", "0"},     // Count flag defaults to 0
		{"quiet", "false"},     // New quiet flag
		{"log-format", "text"}, // New log format flag
		{"log-file", ""},       // New log file flag
		{"raw", "false"},       // New raw flag
		{"jsonl", "false"},     // New jsonl flag
		{"parallel", "1"},      // New parallel flag
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flag := cmd.PersistentFlags().Lookup(tt.name)
			require.NotNil(t, flag, "Flag %s should exist", tt.name)
			assert.Equal(t, tt.defaultValue, flag.DefValue, "Flag %s should have correct default", tt.name)
		})
	}
}

func TestRootCmdFlagsInheritedByInvoke(t *testing.T) {
	viper.Reset()

	rootCmd := NewRootCmd()
	invokeCmd := rootCmd.Commands()[0]

	// Test that invoke command inherits all persistent flags from root
	flags := []string{
		"payload", "stdin", "async", "timeout", "jq",
		"role-arn", "role-session-name", "verbosity", "quiet", "log-format", "log-file",
		"raw", "jsonl", "parallel",
	}

	for _, flagName := range flags {
		t.Run(flagName, func(t *testing.T) {
			flag := invokeCmd.InheritedFlags().Lookup(flagName)
			assert.NotNil(t, flag, "Invoke command should inherit flag %s", flagName)
		})
	}
}

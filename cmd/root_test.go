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

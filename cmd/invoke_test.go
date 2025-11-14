package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetPayload(t *testing.T) {
	tests := []struct {
		name        string
		payloadFlag string
		stdinFlag   bool
		setupStdin  func() func()           // Returns cleanup function
		setupFile   func() (string, func()) // Returns filepath and cleanup
		want        []byte
		wantErr     bool
		errContains string
	}{
		{
			name:        "empty payload returns empty bytes",
			payloadFlag: "",
			stdinFlag:   false,
			want:        []byte{},
			wantErr:     false,
		},
		{
			name:        "inline JSON payload",
			payloadFlag: `{"key":"value"}`,
			stdinFlag:   false,
			want:        []byte(`{"key":"value"}`),
			wantErr:     false,
		},
		{
			name:        "inline JSON with special characters",
			payloadFlag: `{"message":"Hello, World!","count":42}`,
			stdinFlag:   false,
			want:        []byte(`{"message":"Hello, World!","count":42}`),
			wantErr:     false,
		},
		{
			name:      "read from file",
			stdinFlag: false,
			setupFile: func() (string, func()) {
				tmpDir := t.TempDir()
				filePath := filepath.Join(tmpDir, "payload.json")
				content := []byte(`{"file":"content"}`)
				err := os.WriteFile(filePath, content, 0644)
				require.NoError(t, err)
				return filePath, func() {}
			},
			want:    []byte(`{"file":"content"}`),
			wantErr: false,
		},
		{
			name:      "read from file with complex JSON",
			stdinFlag: false,
			setupFile: func() (string, func()) {
				tmpDir := t.TempDir()
				filePath := filepath.Join(tmpDir, "complex.json")
				content := []byte(`{"nested":{"array":[1,2,3],"object":{"key":"value"}}}`)
				err := os.WriteFile(filePath, content, 0644)
				require.NoError(t, err)
				return filePath, func() {}
			},
			want:    []byte(`{"nested":{"array":[1,2,3],"object":{"key":"value"}}}`),
			wantErr: false,
		},
		{
			name:      "read from stdin",
			stdinFlag: true,
			setupStdin: func() func() {
				oldStdin := os.Stdin
				r, w, _ := os.Pipe()
				os.Stdin = r
				go func() {
					_, _ = w.Write([]byte(`{"stdin":"data"}`))
					_ = w.Close()
				}()
				return func() { os.Stdin = oldStdin }
			},
			want:    []byte(`{"stdin":"data"}`),
			wantErr: false,
		},
		{
			name:      "read empty stdin",
			stdinFlag: true,
			setupStdin: func() func() {
				oldStdin := os.Stdin
				r, w, _ := os.Pipe()
				os.Stdin = r
				_ = w.Close() // Close immediately to signal EOF
				return func() { os.Stdin = oldStdin }
			},
			want:    []byte{},
			wantErr: false,
		},
		{
			name:        "conflict: both payload and stdin",
			payloadFlag: `{"key":"value"}`,
			stdinFlag:   true,
			wantErr:     true,
			errContains: "cannot use both --payload and --stdin",
		},
		{
			name:        "non-existent file treated as inline JSON",
			payloadFlag: "/nonexistent/file.json",
			stdinFlag:   false,
			want:        []byte("/nonexistent/file.json"),
			wantErr:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Setup file if needed
			payloadFlag := tt.payloadFlag
			if tt.setupFile != nil {
				filePath, cleanup := tt.setupFile()
				defer cleanup()
				payloadFlag = filePath
			}

			// Setup stdin if needed
			if tt.setupStdin != nil {
				cleanup := tt.setupStdin()
				defer cleanup()
			}

			got, err := getPayload(payloadFlag, tt.stdinFlag)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGetPayloadLargeFile(t *testing.T) {
	// Test reading a large file
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "large.json")

	// Create a large JSON array
	var buf bytes.Buffer
	buf.WriteString(`{"items":[`)
	for i := range 1000 {
		if i > 0 {
			buf.WriteString(",")
		}
		buf.WriteString(`{"id":`)
		buf.WriteString(string(rune('0' + (i % 10))))
		buf.WriteString(`}`)
	}
	buf.WriteString(`]}`)

	err := os.WriteFile(filePath, buf.Bytes(), 0644)
	require.NoError(t, err)

	got, err := getPayload(filePath, false)
	require.NoError(t, err)
	assert.Equal(t, buf.Bytes(), got)
}

func TestNewInvokeCmd(t *testing.T) {
	// Reset viper for each test
	viper.Reset()

	// Create root command first (which defines persistent flags)
	rootCmd := NewRootCmd()
	// Get the invoke subcommand from root's children
	cmd := rootCmd.Commands()[0]

	// Test command is created
	require.NotNil(t, cmd)
	assert.Equal(t, "invoke", cmd.Name())

	// Test flags are inherited from root as persistent flags
	// They appear in InheritedFlags() since they're defined on the parent
	assert.NotNil(t, cmd.InheritedFlags().Lookup("payload"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("stdin"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("async"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("timeout"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("jq"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("role-arn"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("role-session-name"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("verbosity"))
	assert.NotNil(t, cmd.InheritedFlags().Lookup("log-file"))

	// Test command accepts at most 1 arg (function ARN)
	err := cmd.Args(cmd, []string{"arn:aws:lambda:us-east-1:123456789012:function:test"})
	assert.NoError(t, err)

	// Test with too many args
	err = cmd.Args(cmd, []string{"arg1", "arg2"})
	assert.Error(t, err)
}

func TestGetPayloadSymlinks(t *testing.T) {
	// Test reading from symlinked file
	tmpDir := t.TempDir()

	// Create original file
	originalPath := filepath.Join(tmpDir, "original.json")
	content := []byte(`{"symlink":"test"}`)
	err := os.WriteFile(originalPath, content, 0644)
	require.NoError(t, err)

	// Create symlink
	symlinkPath := filepath.Join(tmpDir, "symlink.json")
	err = os.Symlink(originalPath, symlinkPath)
	require.NoError(t, err)

	// Test reading from symlink
	got, err := getPayload(symlinkPath, false)
	require.NoError(t, err)
	assert.Equal(t, content, got)
}

func TestGetPayloadWithDifferentFileTypes(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		content  []byte
	}{
		{
			name:     "json file",
			filename: "test.json",
			content:  []byte(`{"type":"json"}`),
		},
		{
			name:     "txt file with JSON",
			filename: "test.txt",
			content:  []byte(`{"type":"txt"}`),
		},
		{
			name:     "no extension",
			filename: "payload",
			content:  []byte(`{"type":"none"}`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, tt.filename)
			err := os.WriteFile(filePath, tt.content, 0644)
			require.NoError(t, err)

			got, err := getPayload(filePath, false)
			require.NoError(t, err)
			assert.Equal(t, tt.content, got)
		})
	}
}

package output

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyJQ(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		jqExpr  string
		want    string
		wantErr bool
	}{
		{
			name:    "empty expression passthrough",
			data:    []byte(`{"key":"value"}`),
			jqExpr:  "",
			want:    `{"key":"value"}`,
			wantErr: false,
		},
		{
			name:    "extract field",
			data:    []byte(`{"payload":{"nested":"data"},"other":"field"}`),
			jqExpr:  ".payload",
			want:    `{"nested":"data"}`,
			wantErr: false,
		},
		{
			name:    "extract nested field",
			data:    []byte(`{"payload":{"nested":{"deep":"value"}}}`),
			jqExpr:  ".payload.nested.deep",
			want:    `"value"`,
			wantErr: false,
		},
		{
			name:    "extract status_code",
			data:    []byte(`{"status_code":200,"success":true}`),
			jqExpr:  ".status_code",
			want:    `200`,
			wantErr: false,
		},
		{
			name:    "filter array",
			data:    []byte(`{"items":[{"id":1,"name":"a"},{"id":2,"name":"b"}]}`),
			jqExpr:  ".items[] | select(.id == 2)",
			want:    `{"id":2,"name":"b"}`,
			wantErr: false,
		},
		{
			name:    "invalid jq syntax",
			data:    []byte(`{"key":"value"}`),
			jqExpr:  ".[[invalid",
			want:    "",
			wantErr: true,
		},
		{
			name:    "field does not exist returns null",
			data:    []byte(`{"key":"value"}`),
			jqExpr:  ".nonexistent",
			want:    `null`,
			wantErr: false,
		},
		{
			name:    "complex expression",
			data:    []byte(`{"payload":{"items":[1,2,3,4,5]}}`),
			jqExpr:  ".payload.items | map(. * 2)",
			want:    `[2,4,6,8,10]`,
			wantErr: false,
		},
		{
			name:    "unicode characters",
			data:    []byte(`{"message":"こんにちは","emoji":"😀"}`),
			jqExpr:  ".message",
			want:    `"こんにちは"`,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ApplyJQ(tt.data, tt.jqExpr)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			// Normalize JSON for comparison (remove whitespace differences)
			var gotJSON, wantJSON interface{}
			require.NoError(t, json.Unmarshal(got, &gotJSON))
			require.NoError(t, json.Unmarshal([]byte(tt.want), &wantJSON))
			assert.Equal(t, wantJSON, gotJSON)
		})
	}
}

func TestPrintJSON(t *testing.T) {
	tests := []struct {
		name    string
		resp    Response
		wantErr bool
	}{
		{
			name: "success response with all fields",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				Payload:     json.RawMessage(`{"result":"data"}`),
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			wantErr: false,
		},
		{
			name: "error response",
			resp: Response{
				Success:     false,
				Error:       "Lambda function error",
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			wantErr: false,
		},
		{
			name: "response with empty payload",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				Payload:     json.RawMessage(`{}`),
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			wantErr: false,
		},
		{
			name: "response with omitempty fields",
			resp: Response{
				Success:     true,
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout
			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			err := PrintJSON(tt.resp)

			// Restore stdout
			_ = w.Close()
			os.Stdout = oldStdout

			// Read captured output
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)

			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			// Verify output is valid JSON
			var result Response
			require.NoError(t, json.Unmarshal(buf.Bytes(), &result))

			// Verify fields match
			assert.Equal(t, tt.resp.Success, result.Success)
			assert.Equal(t, tt.resp.FunctionARN, result.FunctionARN)
			if tt.resp.StatusCode != 0 {
				assert.Equal(t, tt.resp.StatusCode, result.StatusCode)
			}
		})
	}
}

func TestPrintSuccess(t *testing.T) {
	tests := []struct {
		name        string
		functionARN string
		statusCode  int
		payload     []byte
		wantErr     bool
	}{
		{
			name:        "valid success response",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			statusCode:  200,
			payload:     []byte(`{"result":"success"}`),
			wantErr:     false,
		},
		{
			name:        "async success (202)",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			statusCode:  202,
			payload:     []byte(`{}`),
			wantErr:     false,
		},
		{
			name:        "empty payload",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			statusCode:  200,
			payload:     []byte(`{}`),
			wantErr:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout
			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			err := PrintSuccess(tt.functionARN, tt.statusCode, tt.payload)

			// Restore stdout
			_ = w.Close()
			os.Stdout = oldStdout

			// Read captured output
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)

			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			// Verify output structure
			var result Response
			require.NoError(t, json.Unmarshal(buf.Bytes(), &result))
			assert.True(t, result.Success)
			assert.Equal(t, tt.statusCode, result.StatusCode)
			assert.Equal(t, tt.functionARN, result.FunctionARN)
		})
	}
}

func TestPrintError(t *testing.T) {
	tests := []struct {
		name        string
		functionARN string
		errorMsg    string
	}{
		{
			name:        "simple error",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			errorMsg:    "Lambda function error",
		},
		{
			name:        "timeout error",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			errorMsg:    "context deadline exceeded",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout and stderr
			oldStdout := os.Stdout
			oldStderr := os.Stderr
			r, w, _ := os.Pipe()
			rErr, wErr, _ := os.Pipe()
			os.Stdout = w
			os.Stderr = wErr

			err := PrintError(tt.functionARN, tt.errorMsg)

			// Restore stdout and stderr
			_ = w.Close()
			_ = wErr.Close()
			os.Stdout = oldStdout
			os.Stderr = oldStderr

			// Read captured output
			var bufOut, bufErr bytes.Buffer
			_, _ = io.Copy(&bufOut, r)
			_, _ = io.Copy(&bufErr, rErr)

			// Verify error is returned
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errorMsg)

			// Verify JSON output to stdout
			var result Response
			require.NoError(t, json.Unmarshal(bufOut.Bytes(), &result))
			assert.False(t, result.Success)
			assert.Equal(t, tt.errorMsg, result.Error)
			assert.Equal(t, tt.functionARN, result.FunctionARN)
		})
	}
}

func TestPrintWithJQ(t *testing.T) {
	tests := []struct {
		name    string
		resp    Response
		jqExpr  string
		want    string
		wantErr bool
	}{
		{
			name: "no jq filter",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				Payload:     json.RawMessage(`{"key":"value"}`),
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			jqExpr:  "",
			wantErr: false,
		},
		{
			name: "extract payload field",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				Payload:     json.RawMessage(`{"result":"data"}`),
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			jqExpr:  ".payload",
			want:    `{"result":"data"}`,
			wantErr: false,
		},
		{
			name: "extract status code",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			jqExpr:  ".status_code",
			want:    `200`,
			wantErr: false,
		},
		{
			name: "invalid jq expression",
			resp: Response{
				Success:     true,
				StatusCode:  200,
				FunctionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			},
			jqExpr:  ".[[invalid",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout
			oldStdout := os.Stdout
			r, w, _ := os.Pipe()
			os.Stdout = w

			err := PrintWithJQ(tt.resp, tt.jqExpr)

			// Restore stdout
			_ = w.Close()
			os.Stdout = oldStdout

			// Read captured output
			var buf bytes.Buffer
			_, _ = io.Copy(&buf, r)

			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)

			// For empty jq expression, verify full response
			if tt.jqExpr == "" {
				var result Response
				require.NoError(t, json.Unmarshal(buf.Bytes(), &result))
				assert.Equal(t, tt.resp.Success, result.Success)
				return
			}

			// For jq filters, verify filtered output
			if tt.want != "" {
				output := strings.TrimSpace(buf.String())
				var gotJSON, wantJSON interface{}
				require.NoError(t, json.Unmarshal([]byte(output), &gotJSON))
				require.NoError(t, json.Unmarshal([]byte(tt.want), &wantJSON))
				assert.Equal(t, wantJSON, gotJSON)
			}
		})
	}
}

func TestPrintErrorWithMessage(t *testing.T) {
	tests := []struct {
		name        string
		functionARN string
		errorMsg    string
		jqExpr      string
	}{
		{
			name:        "error without jq filter",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			errorMsg:    "Lambda invocation failed",
			jqExpr:      "",
		},
		{
			name:        "error with jq filter",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			errorMsg:    "Lambda invocation failed",
			jqExpr:      ".error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Capture stdout and stderr
			oldStdout := os.Stdout
			oldStderr := os.Stderr
			rOut, wOut, _ := os.Pipe()
			rErr, wErr, _ := os.Pipe()
			os.Stdout = wOut
			os.Stderr = wErr

			err := PrintErrorWithMessage(tt.functionARN, tt.errorMsg, tt.jqExpr)

			// Restore stdout and stderr
			_ = wOut.Close()
			_ = wErr.Close()
			os.Stdout = oldStdout
			os.Stderr = oldStderr

			// Read captured outputs
			var bufOut, bufErr bytes.Buffer
			_, _ = io.Copy(&bufOut, rOut)
			_, _ = io.Copy(&bufErr, rErr)

			// Verify error is returned
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.errorMsg)

			// Verify stderr contains error message
			stderrOutput := bufErr.String()
			assert.Contains(t, stderrOutput, "Error:")
			assert.Contains(t, stderrOutput, tt.errorMsg)

			// Verify stdout contains JSON (possibly filtered)
			stdoutOutput := strings.TrimSpace(bufOut.String())
			switch tt.jqExpr {
			case "":
				// Full JSON response
				var result Response
				require.NoError(t, json.Unmarshal([]byte(stdoutOutput), &result))
				assert.False(t, result.Success)
				assert.Equal(t, tt.errorMsg, result.Error)
			case ".error":
				// Just the error message
				assert.Contains(t, stdoutOutput, tt.errorMsg)
			}
		})
	}
}

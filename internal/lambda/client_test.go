package lambda

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testLogger creates a logger for testing
func testLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: level,
	}))
}

func TestNewClientWithAPI(t *testing.T) {
	tests := []struct {
		name     string
		logLevel slog.Level
	}{
		{
			name:     "create client with debug logger",
			logLevel: slog.LevelDebug,
		},
		{
			name:     "create client with warn logger",
			logLevel: slog.LevelWarn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAPI := &MockLambdaAPI{}
			logger := testLogger(tt.logLevel)
			client := NewClientWithAPI(mockAPI, Config{
				Timeout: 30 * time.Second,
				Logger:  logger,
			})

			require.NotNil(t, client)
			assert.NotNil(t, client.logger)
			assert.Equal(t, mockAPI, client.svc)
		})
	}
}

func TestInvokeSync(t *testing.T) {
	tests := []struct {
		name        string
		functionARN string
		payload     []byte
		mockOutput  *lambda.InvokeOutput
		mockError   error
		wantResult  *InvokeResult
		wantErr     bool
		errContains string
	}{
		{
			name:        "successful invocation",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockOutput: &lambda.InvokeOutput{
				StatusCode: 200,
				Payload:    []byte(`{"result":"success"}`),
			},
			wantResult: &InvokeResult{
				StatusCode: 200,
				Payload:    []byte(`{"result":"success"}`),
			},
			wantErr: false,
		},
		{
			name:        "empty payload",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{}`),
			mockOutput: &lambda.InvokeOutput{
				StatusCode: 200,
				Payload:    []byte(`{}`),
			},
			wantResult: &InvokeResult{
				StatusCode: 200,
				Payload:    []byte(`{}`),
			},
			wantErr: false,
		},
		{
			name:        "lambda function error",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockOutput: &lambda.InvokeOutput{
				StatusCode:    200,
				FunctionError: aws.String("Unhandled"),
				Payload:       []byte(`{"errorMessage":"Runtime error"}`),
			},
			wantResult: &InvokeResult{
				StatusCode: 200,
				Payload:    []byte(`{"errorMessage":"Runtime error"}`),
			},
			wantErr:     true,
			errContains: "lambda function error: Unhandled",
		},
		{
			name:        "network timeout",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockError:   context.DeadlineExceeded,
			wantErr:     true,
			errContains: "failed to invoke Lambda",
		},
		{
			name:        "invalid ARN error",
			functionARN: "invalid-arn",
			payload:     []byte(`{"key":"value"}`),
			mockError:   errors.New("InvalidParameterValueException: Invalid function name"),
			wantErr:     true,
			errContains: "failed to invoke Lambda",
		},
		{
			name:        "service unavailable",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockError:   errors.New("ServiceException: Service is temporarily unavailable"),
			wantErr:     true,
			errContains: "failed to invoke Lambda",
		},
		{
			name:        "throttling error",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockError:   errors.New("TooManyRequestsException: Rate exceeded"),
			wantErr:     true,
			errContains: "failed to invoke Lambda",
		},
		{
			name:        "large payload",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     make([]byte, 1024*100), // 100KB payload
			mockOutput: &lambda.InvokeOutput{
				StatusCode: 200,
				Payload:    []byte(`{"result":"processed large payload"}`),
			},
			wantResult: &InvokeResult{
				StatusCode: 200,
				Payload:    []byte(`{"result":"processed large payload"}`),
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAPI := &MockLambdaAPI{
				InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
					// Verify invocation type is RequestResponse
					assert.Equal(t, "RequestResponse", string(params.InvocationType))
					assert.Equal(t, aws.String(tt.functionARN), params.FunctionName)
					assert.Equal(t, tt.payload, params.Payload)

					if tt.mockError != nil {
						return nil, tt.mockError
					}
					return tt.mockOutput, nil
				},
			}

			client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelWarn)})
			ctx := context.Background()

			result, err := client.InvokeSync(ctx, tt.functionARN, tt.payload)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				// Result can be nil or contain partial data on error
				if result != nil && tt.wantResult != nil {
					assert.Equal(t, tt.wantResult.StatusCode, result.StatusCode)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, tt.wantResult.StatusCode, result.StatusCode)
			assert.Equal(t, tt.wantResult.Payload, result.Payload)
		})
	}
}

func TestInvokeSyncWithVerbose(t *testing.T) {
	mockAPI := &MockLambdaAPI{
		InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
			return &lambda.InvokeOutput{
				StatusCode: 200,
				Payload:    []byte(`{"result":"success"}`),
			}, nil
		},
	}

	// Test with verbose enabled (should not panic or error)
	client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelDebug)})
	ctx := context.Background()

	result, err := client.InvokeSync(ctx, "arn:aws:lambda:us-east-1:123456789012:function:test", []byte(`{}`))

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, 200, result.StatusCode)
}

func TestInvokeSyncWithContext(t *testing.T) {
	tests := []struct {
		name       string
		setupCtx   func() (context.Context, context.CancelFunc)
		wantErr    bool
		errMessage string
	}{
		{
			name: "context with timeout",
			setupCtx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 5*time.Second)
			},
			wantErr: false,
		},
		{
			name: "context already cancelled",
			setupCtx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel() // Cancel immediately
				return ctx, cancel
			},
			wantErr:    true,
			errMessage: "context canceled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAPI := &MockLambdaAPI{
				InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
					// Check if context is already done
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					default:
						return &lambda.InvokeOutput{
							StatusCode: 200,
							Payload:    []byte(`{}`),
						}, nil
					}
				},
			}

			client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelWarn)})
			ctx, cancel := tt.setupCtx()
			defer cancel()

			_, err := client.InvokeSync(ctx, "arn:aws:lambda:us-east-1:123456789012:function:test", []byte(`{}`))

			if tt.wantErr {
				require.Error(t, err)
				if tt.errMessage != "" {
					assert.Contains(t, err.Error(), tt.errMessage)
				}
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestInvokeAsync(t *testing.T) {
	tests := []struct {
		name        string
		functionARN string
		payload     []byte
		mockOutput  *lambda.InvokeOutput
		mockError   error
		wantResult  *InvokeResult
		wantErr     bool
		errContains string
	}{
		{
			name:        "successful async invocation",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockOutput: &lambda.InvokeOutput{
				StatusCode: 202,
				Payload:    []byte(``), // Async typically has no payload
			},
			wantResult: &InvokeResult{
				StatusCode: 202,
				Payload:    []byte(``),
			},
			wantErr: false,
		},
		{
			name:        "async with empty payload",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{}`),
			mockOutput: &lambda.InvokeOutput{
				StatusCode: 202,
			},
			wantResult: &InvokeResult{
				StatusCode: 202,
			},
			wantErr: false,
		},
		{
			name:        "async network timeout",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockError:   context.DeadlineExceeded,
			wantErr:     true,
			errContains: "failed to invoke Lambda asynchronously",
		},
		{
			name:        "async with invalid ARN",
			functionARN: "invalid-arn",
			payload:     []byte(`{"key":"value"}`),
			mockError:   errors.New("InvalidParameterValueException"),
			wantErr:     true,
			errContains: "failed to invoke Lambda asynchronously",
		},
		{
			name:        "async throttling",
			functionARN: "arn:aws:lambda:us-east-1:123456789012:function:test",
			payload:     []byte(`{"key":"value"}`),
			mockError:   errors.New("TooManyRequestsException: Rate exceeded"),
			wantErr:     true,
			errContains: "failed to invoke Lambda asynchronously",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAPI := &MockLambdaAPI{
				InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
					// Verify invocation type is Event (async)
					assert.Equal(t, "Event", string(params.InvocationType))
					assert.Equal(t, aws.String(tt.functionARN), params.FunctionName)
					assert.Equal(t, tt.payload, params.Payload)

					if tt.mockError != nil {
						return nil, tt.mockError
					}
					return tt.mockOutput, nil
				},
			}

			client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelWarn)})
			ctx := context.Background()

			result, err := client.InvokeAsync(ctx, tt.functionARN, tt.payload)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)
			assert.Equal(t, tt.wantResult.StatusCode, result.StatusCode)
		})
	}
}

func TestInvokeAsyncWithVerbose(t *testing.T) {
	mockAPI := &MockLambdaAPI{
		InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
			return &lambda.InvokeOutput{
				StatusCode: 202,
			}, nil
		},
	}

	// Test with verbose enabled
	client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelDebug)})
	ctx := context.Background()

	result, err := client.InvokeAsync(ctx, "arn:aws:lambda:us-east-1:123456789012:function:test", []byte(`{}`))

	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, 202, result.StatusCode)
}

func TestInvokeSyncVsAsync(t *testing.T) {
	// Test that sync and async use different invocation types
	var capturedInvocationType string

	mockAPI := &MockLambdaAPI{
		InvokeFn: func(ctx context.Context, params *lambda.InvokeInput, optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
			capturedInvocationType = string(params.InvocationType)
			statusCode := 200
			if capturedInvocationType == "Event" {
				statusCode = 202
			}
			return &lambda.InvokeOutput{
				StatusCode: int32(statusCode),
			}, nil
		},
	}

	client := NewClientWithAPI(mockAPI, Config{Logger: testLogger(slog.LevelWarn)})
	ctx := context.Background()
	functionARN := "arn:aws:lambda:us-east-1:123456789012:function:test"
	payload := []byte(`{}`)

	// Test sync
	result, err := client.InvokeSync(ctx, functionARN, payload)
	require.NoError(t, err)
	assert.Equal(t, "RequestResponse", capturedInvocationType)
	assert.Equal(t, 200, result.StatusCode)

	// Test async
	result, err = client.InvokeAsync(ctx, functionARN, payload)
	require.NoError(t, err)
	assert.Equal(t, "Event", capturedInvocationType)
	assert.Equal(t, 202, result.StatusCode)
}

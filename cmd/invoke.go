package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nexthink-oss/lambda/internal/lambda"
	"github.com/nexthink-oss/lambda/internal/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// commandConfig holds all configuration values from Viper
type commandConfig struct {
	Payload         string
	Stdin           bool
	Async           bool
	Timeout         time.Duration
	JQ              string
	Raw             bool
	JSONL           bool
	Parallel        int
	RoleARN         string
	RoleSessionName string
}

// loadConfig retrieves all configuration from Viper
func loadConfig() commandConfig {
	return commandConfig{
		Payload:         viper.GetString("payload"),
		Stdin:           viper.GetBool("stdin"),
		Async:           viper.GetBool("async"),
		Timeout:         viper.GetDuration("timeout"),
		JQ:              viper.GetString("jq"),
		Raw:             viper.GetBool("raw"),
		JSONL:           viper.GetBool("jsonl"),
		Parallel:        viper.GetInt("parallel"),
		RoleARN:         viper.GetString("role_arn"),
		RoleSessionName: viper.GetString("role_session_name"),
	}
}

// createLambdaClient creates a configured Lambda client with the given logger
func createLambdaClient(ctx context.Context, cfg commandConfig, logger *slog.Logger) (*lambda.Client, error) {
	return lambda.NewClient(ctx, lambda.Config{
		Timeout:         cfg.Timeout,
		Logger:          logger,
		RoleARN:         cfg.RoleARN,
		RoleSessionName: cfg.RoleSessionName,
	})
}

// createErrorResponse creates a standardized error response
func createErrorResponse(functionName, errorMsg string, lineNumber int) output.Response {
	return output.Response{
		Success:     false,
		Error:       errorMsg,
		FunctionARN: functionName,
		LineNumber:  lineNumber,
	}
}

// createSuccessResponse creates a standardized success response from Lambda result
func createSuccessResponse(functionName string, result *lambda.InvokeResult, lineNumber int) output.Response {
	return output.Response{
		Success:     true,
		StatusCode:  result.StatusCode,
		Payload:     result.Payload,
		FunctionARN: functionName,
		LineNumber:  lineNumber,
	}
}

// NewInvokeCmd creates and returns the invoke subcommand
func NewInvokeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "invoke [function-name-or-arn]",
		Short: "Invoke an AWS Lambda function",
		Long: `Invoke an AWS Lambda function with JSON payload.

The invoke command triggers AWS Lambda functions using the AWS SDK v2 with
the default credential chain to authenticate, and returns Lambda execution
results in JSON format.

Function identifier formats supported:
  - Function name:       my-function
  - Name with qualifier: my-function:prod or my-function:$LATEST
  - Full ARN:            arn:aws:lambda:us-east-1:123456789012:function:my-function
  - Partial ARN:         123456789012:function:my-function

When using function names, AWS automatically resolves the account ID from your
credentials and the region from your AWS configuration (AWS_REGION environment
variable or ~/.aws/config). This works seamlessly with aws-vault and other
credential management tools.

Configuration via environment variables:
  LAMBDA_FUNCTION_ARN            - Target Lambda function (name or ARN)
  LAMBDA_ROLE_ARN                - IAM role ARN to assume
  LAMBDA_ROLE_SESSION_NAME       - Session name for assumed role
  LAMBDA_PAYLOAD                 - JSON payload
  LAMBDA_STDIN                   - Read from stdin (true/false)
  LAMBDA_ASYNC                   - Async invocation (true/false)
  LAMBDA_TIMEOUT                 - Timeout duration (e.g., "5m")
  LAMBDA_VERBOSE                 - Verbose logging (true/false)
  LAMBDA_JQ                      - jq filter expression

Examples:
  # Simple function name (most common - uses empty payload by default)
  lambda invoke my-function

  # With payload data
  lambda invoke my-function --payload '{"key":"value"}'

  # With aws-vault for credential management
  aws-vault exec dev-profile -- lambda invoke my-function

  # With IAM role assumption
  lambda invoke my-function --role-arn arn:aws:iam::123456789012:role/LambdaInvoker

  # Cross-account invocation with role assumption
  lambda invoke my-function --role-arn arn:aws:iam::999999999999:role/CrossAccountRole

  # Function with alias/version qualifier
  lambda invoke my-function:prod --payload '{"key":"value"}'

  # Asynchronous invocation
  lambda invoke --async my-function --payload '{"key":"value"}'

  # Read payload from stdin
  echo '{"key":"value"}' | lambda invoke --stdin my-function

  # Filter output with jq
  lambda invoke --jq '.payload' my-function --payload '{"result":"data"}'

  # Using full ARN (still supported)
  lambda invoke arn:aws:lambda:us-east-1:123456789012:function:my-function

  # Using environment variables
  export LAMBDA_FUNCTION_ARN="my-function"
  export LAMBDA_PAYLOAD='{"key":"value"}'
  lambda invoke

  # Using environment variables with role assumption
  export LAMBDA_ROLE_ARN="arn:aws:iam::123456789012:role/LambdaRole"
  lambda invoke my-function

  # Short form (invoke is default subcommand)
  lambda my-function`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          runInvoke,
	}

	// Flags are inherited as persistent flags from root command
	return cmd
}

func runInvoke(cmd *cobra.Command, args []string) error {
	// Get function name from args or viper
	var functionName string
	if len(args) > 0 {
		functionName = args[0]
	} else {
		functionName = viper.GetString("function_arn")
	}

	if functionName == "" {
		return cmd.Help()
	}

	// Load all config from Viper (handles priority: flags > env > defaults automatically)
	cfg := loadConfig()

	// Get logger and output writer from context (initialized in PersistentPreRun)
	logger := getLogger(cmd)
	outWriter := getOutputWriter(cmd)

	// Validate flag combinations
	if cfg.JSONL && !cfg.Stdin {
		return output.PrintErrorWithMessage(outWriter, functionName, "--jsonl requires --stdin", cfg.JQ)
	}
	if cfg.JSONL && cfg.Raw {
		return output.PrintErrorWithMessage(outWriter, functionName, "--jsonl and --raw are mutually exclusive", cfg.JQ)
	}
	if cfg.JSONL && cfg.Payload != "" {
		return output.PrintErrorWithMessage(outWriter, functionName, "--jsonl cannot be used with --payload", cfg.JQ)
	}
	if cfg.Parallel > 1 && !cfg.JSONL {
		return output.PrintErrorWithMessage(outWriter, functionName, "--parallel requires --jsonl", cfg.JQ)
	}
	if cfg.Parallel < 1 || cfg.Parallel > 100 {
		return output.PrintErrorWithMessage(outWriter, functionName, "--parallel must be between 1 and 100", cfg.JQ)
	}

	// Validate jq expression early
	if cfg.JQ != "" {
		if _, err := output.ApplyJQ([]byte("{}"), cfg.JQ); err != nil {
			return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("invalid jq expression: %v", err), "")
		}
	}

	// Route to JSONL processing if enabled
	if cfg.JSONL {
		return processJSONL(cmd, functionName, cfg)
	}

	// Get payload
	payloadBytes, err := getPayload(cfg.Payload, cfg.Stdin)
	if err != nil {
		return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("failed to get payload: %v", err), cfg.JQ)
	}

	// Validate payload is valid JSON (skip for --raw)
	if !cfg.Raw && len(payloadBytes) > 0 && !json.Valid(payloadBytes) {
		return output.PrintErrorWithMessage(outWriter, functionName, "payload is not valid JSON", cfg.JQ)
	}

	// If no payload provided, use empty JSON object (unless --raw)
	if len(payloadBytes) == 0 && !cfg.Raw {
		payloadBytes = []byte("{}")
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	// Create Lambda client
	client, err := createLambdaClient(ctx, cfg, logger)
	if err != nil {
		return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("failed to create Lambda client: %v", err), cfg.JQ)
	}

	// Invoke Lambda
	var result *lambda.InvokeResult
	if cfg.Async {
		result, err = client.InvokeAsync(ctx, functionName, payloadBytes)
	} else {
		result, err = client.InvokeSync(ctx, functionName, payloadBytes)
	}

	if err != nil {
		return output.PrintErrorWithMessage(outWriter, functionName, err.Error(), cfg.JQ)
	}

	// Print success response with optional jq filtering
	resp := createSuccessResponse(functionName, result, 0)

	if err := output.PrintWithJQ(outWriter, resp, cfg.JQ); err != nil {
		return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("failed to format output: %v", err), "")
	}

	return nil
}

// processJSONL handles JSONL batch processing with parallel workers
func processJSONL(cmd *cobra.Command, functionName string, cfg commandConfig) error {
	logger := getLogger(cmd)
	outWriter := getOutputWriter(cmd)

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	// Create Lambda client
	client, err := createLambdaClient(ctx, cfg, logger)
	if err != nil {
		return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("failed to create Lambda client: %v", err), cfg.JQ)
	}

	// Channel for input lines
	type jsonlInput struct {
		lineNum int
		payload []byte
	}
	inputCh := make(chan jsonlInput, cfg.Parallel*2)
	resultsCh := make(chan output.Response, cfg.Parallel*2)

	// Worker pool
	var wg sync.WaitGroup
	for i := 0; i < cfg.Parallel; i++ {
		wg.Go(func() {
			for input := range inputCh {
				// Validate JSON
				if !json.Valid(input.payload) {
					resultsCh <- createErrorResponse(functionName, "invalid JSON", input.lineNum)
					continue
				}

				// Invoke Lambda
				var result *lambda.InvokeResult
				var err error
				if cfg.Async {
					result, err = client.InvokeAsync(ctx, functionName, input.payload)
				} else {
					result, err = client.InvokeSync(ctx, functionName, input.payload)
				}

				if err != nil {
					resultsCh <- createErrorResponse(functionName, err.Error(), input.lineNum)
					continue
				}

				resultsCh <- createSuccessResponse(functionName, result, input.lineNum)
			}
		})
	}

	// Result collector
	var results []output.Response
	var resultMu sync.Mutex
	var collectorWg sync.WaitGroup
	collectorWg.Go(func() {
		for result := range resultsCh {
			resultMu.Lock()
			results = append(results, result)
			resultMu.Unlock()
		}
	})

	// Read JSONL from stdin
	scanner := bufio.NewScanner(os.Stdin)
	lineNum := 1
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			lineNum++
			continue // Skip empty lines
		}

		// Make a copy since scanner reuses buffer
		payload := make([]byte, len(line))
		copy(payload, line)

		inputCh <- jsonlInput{
			lineNum: lineNum,
			payload: payload,
		}
		lineNum++
	}

	if err := scanner.Err(); err != nil {
		close(inputCh)
		return output.PrintErrorWithMessage(outWriter, functionName, fmt.Sprintf("failed to read stdin: %v", err), cfg.JQ)
	}

	// Close input channel and wait for workers
	close(inputCh)
	wg.Wait()
	close(resultsCh)

	// Wait for result collector to finish processing all results
	collectorWg.Wait()

	// Sort results by line number
	sort.Slice(results, func(i, j int) bool {
		return results[i].LineNumber < results[j].LineNumber
	})

	// Print results
	return output.PrintJSONLResults(outWriter, results, cfg.JQ)
}

// getPayload retrieves the payload from the appropriate source
func getPayload(payloadFlag string, stdinFlag bool) ([]byte, error) {
	// Check for conflicting flags
	if payloadFlag != "" && stdinFlag {
		return nil, fmt.Errorf("cannot use both --payload and --stdin")
	}

	// Read from stdin
	if stdinFlag {
		return io.ReadAll(os.Stdin)
	}

	// No payload specified
	if payloadFlag == "" {
		return []byte{}, nil
	}

	// Check if payload has file:// prefix
	hasFilePrefix := strings.HasPrefix(payloadFlag, "file://")
	if hasFilePrefix && stdinFlag {
		return nil, fmt.Errorf("cannot use both --payload file:// and --stdin")
	}

	// If file:// prefix was used, strip it and read from the extracted path
	if hasFilePrefix {
		// Strip file:// or file:/// prefix
		// file:///absolute/path -> /absolute/path (triple slash)
		// file://relative/path -> relative/path (double slash)
		filePath := strings.TrimPrefix(payloadFlag, "file://")
		return os.ReadFile(filePath)
	}

	// Check if payload is a file path (auto-detection)
	if _, err := os.Stat(payloadFlag); err == nil {
		return os.ReadFile(payloadFlag)
	}

	// Treat as inline JSON
	return []byte(payloadFlag), nil
}

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/nexthink-oss/lambda/internal/lambda"
	"github.com/nexthink-oss/lambda/internal/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// NewInvokeCmd creates and returns the invoke subcommand
func NewInvokeCmd() *cobra.Command {
	var (
		payloadFlag string
		stdinFlag   bool
		asyncFlag   bool
		timeoutFlag time.Duration
		jqFlag      string
	)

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
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInvoke(args, payloadFlag, stdinFlag, asyncFlag, timeoutFlag, jqFlag)
		},
	}

	// Define flags
	cmd.Flags().StringVar(&payloadFlag, "payload", "", "JSON payload to send to Lambda (can be inline JSON or path to file)")
	cmd.Flags().BoolVar(&stdinFlag, "stdin", false, "Read payload from stdin")
	cmd.Flags().BoolVar(&asyncFlag, "async", false, "Use asynchronous invocation (Event type)")
	cmd.Flags().DurationVar(&timeoutFlag, "timeout", 5*time.Minute, "Timeout for Lambda invocation")
	cmd.Flags().StringVar(&jqFlag, "jq", "", "jq expression to filter JSON output (e.g., '.payload')")

	// Bind flags to Viper
	_ = viper.BindPFlag("payload", cmd.Flags().Lookup("payload"))
	_ = viper.BindPFlag("stdin", cmd.Flags().Lookup("stdin"))
	_ = viper.BindPFlag("async", cmd.Flags().Lookup("async"))
	_ = viper.BindPFlag("timeout", cmd.Flags().Lookup("timeout"))
	_ = viper.BindPFlag("verbose", cmd.Flags().Lookup("verbose"))
	_ = viper.BindPFlag("jq", cmd.Flags().Lookup("jq"))

	return cmd
}

func runInvoke(args []string, payloadFlag string, stdinFlag, asyncFlag bool, timeoutFlag time.Duration, jqFlag string) error {
	// Get function name/ARN from args or environment
	var functionName string
	if len(args) > 0 {
		functionName = args[0]
	} else {
		functionName = viper.GetString("function_arn")
	}

	if functionName == "" {
		return fmt.Errorf("function name or ARN is required (provide as argument or set LAMBDA_FUNCTION_ARN)")
	}

	// Handle Viper overrides for flags
	if viper.IsSet("payload") && payloadFlag == "" {
		payloadFlag = viper.GetString("payload")
	}
	if viper.IsSet("stdin") && !stdinFlag {
		stdinFlag = viper.GetBool("stdin")
	}
	if viper.IsSet("async") && !asyncFlag {
		asyncFlag = viper.GetBool("async")
	}
	if viper.IsSet("timeout") {
		if viperTimeout := viper.GetDuration("timeout"); viperTimeout > 0 {
			timeoutFlag = viperTimeout
		}
	}

	// Get verbose setting from Viper (persistent flag from root command)
	verboseFlag := viper.GetBool("verbose")

	// Validate jq expression early
	if jqFlag != "" {
		if _, err := output.ApplyJQ([]byte("{}"), jqFlag); err != nil {
			_ = output.PrintErrorWithMessage(functionName, fmt.Sprintf("invalid jq expression: %v", err), "")
			os.Exit(1)
		}
	}

	// Disable standard log output unless verbose mode is enabled
	if !verboseFlag {
		log.SetOutput(io.Discard)
	} else {
		log.SetOutput(os.Stderr)
	}

	// Get payload
	payload, err := getPayload(payloadFlag, stdinFlag)
	if err != nil {
		_ = output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to get payload: %v", err), jqFlag)
		os.Exit(1)
	}

	// Validate payload is valid JSON
	if len(payload) > 0 && !json.Valid(payload) {
		_ = output.PrintErrorWithMessage(functionName, "payload is not valid JSON", jqFlag)
		os.Exit(1)
	}

	// If no payload provided, use empty JSON object
	if len(payload) == 0 {
		payload = []byte("{}")
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), timeoutFlag)
	defer cancel()

	// Create Lambda client
	client, err := lambda.NewClient(ctx, lambda.Config{
		Timeout:         timeoutFlag,
		Verbose:         verboseFlag,
		RoleARN:         viper.GetString("role_arn"),
		RoleSessionName: viper.GetString("role_session_name"),
	})
	if err != nil {
		_ = output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to create Lambda client: %v", err), jqFlag)
		os.Exit(1)
	}

	// Invoke Lambda
	var result *lambda.InvokeResult
	if asyncFlag {
		result, err = client.InvokeAsync(ctx, functionName, payload)
	} else {
		result, err = client.InvokeSync(ctx, functionName, payload)
	}

	if err != nil {
		_ = output.PrintErrorWithMessage(functionName, err.Error(), jqFlag)
		os.Exit(1)
	}

	// Print success response with optional jq filtering
	resp := output.Response{
		Success:     true,
		StatusCode:  result.StatusCode,
		Payload:     result.Payload,
		FunctionARN: functionName,
	}

	if err := output.PrintWithJQ(resp, jqFlag); err != nil {
		_ = output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to format output: %v", err), "")
		os.Exit(1)
	}

	return nil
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

	// Check if payload is a file path
	if _, err := os.Stat(payloadFlag); err == nil {
		return os.ReadFile(payloadFlag)
	}

	// Treat as inline JSON
	return []byte(payloadFlag), nil
}

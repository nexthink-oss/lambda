package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/nexthink-oss/lambda/internal/lambda"
	"github.com/nexthink-oss/lambda/internal/output"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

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
	// No need to redefine them here - they're automatically available

	return cmd
}

func runInvoke(cmd *cobra.Command, args []string) error {
	// Get function name from args or viper
	functionName := ""
	if len(args) > 0 {
		functionName = args[0]
	} else {
		functionName = viper.GetString("function_arn")
	}

	if functionName == "" {
		return cmd.Help()
	}

	// Get all config from Viper (handles priority: flags > env > defaults automatically)
	payload := viper.GetString("payload")
	stdin := viper.GetBool("stdin")
	async := viper.GetBool("async")
	timeout := viper.GetDuration("timeout")
	jq := viper.GetString("jq")
	verbose := viper.GetBool("verbose")

	// Validate jq expression early
	if jq != "" {
		if _, err := output.ApplyJQ([]byte("{}"), jq); err != nil {
			return output.PrintErrorWithMessage(functionName, fmt.Sprintf("invalid jq expression: %v", err), "")
		}
	}

	// Configure logging
	if !verbose {
		log.SetOutput(io.Discard)
	} else {
		log.SetOutput(os.Stderr)
	}

	// Get payload
	payloadBytes, err := getPayload(payload, stdin)
	if err != nil {
		return output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to get payload: %v", err), jq)
	}

	// Validate payload is valid JSON
	if len(payloadBytes) > 0 && !json.Valid(payloadBytes) {
		return output.PrintErrorWithMessage(functionName, "payload is not valid JSON", jq)
	}

	// If no payload provided, use empty JSON object
	if len(payloadBytes) == 0 {
		payloadBytes = []byte("{}")
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// Create Lambda client
	client, err := lambda.NewClient(ctx, lambda.Config{
		Timeout:         timeout,
		Verbose:         verbose,
		RoleARN:         viper.GetString("role_arn"),
		RoleSessionName: viper.GetString("role_session_name"),
	})
	if err != nil {
		return output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to create Lambda client: %v", err), jq)
	}

	// Invoke Lambda
	var result *lambda.InvokeResult
	if async {
		result, err = client.InvokeAsync(ctx, functionName, payloadBytes)
	} else {
		result, err = client.InvokeSync(ctx, functionName, payloadBytes)
	}

	if err != nil {
		return output.PrintErrorWithMessage(functionName, err.Error(), jq)
	}

	// Print success response with optional jq filtering
	resp := output.Response{
		Success:     true,
		StatusCode:  result.StatusCode,
		Payload:     result.Payload,
		FunctionARN: functionName,
	}

	if err := output.PrintWithJQ(resp, jq); err != nil {
		return output.PrintErrorWithMessage(functionName, fmt.Sprintf("failed to format output: %v", err), "")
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

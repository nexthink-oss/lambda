package lambda

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

const (
	// ARN validation patterns for IAM role ARNs
	arnPrefix     = "arn:aws"
	arnIAMPattern = ":iam::"
	arnRoleType   = ":role/"
)

// Client wraps the AWS Lambda client with additional configuration
type Client struct {
	svc     LambdaAPI
	verbose bool
}

// logf logs a formatted message if verbose mode is enabled
func (c *Client) logf(format string, v ...any) {
	if c.verbose {
		log.Printf(format, v...)
	}
}

// Config holds configuration for the Lambda client
type Config struct {
	Timeout         time.Duration
	Verbose         bool
	RoleARN         string // IAM role ARN to assume before invoking Lambda
	RoleSessionName string // Session name for assumed role (appears in CloudTrail)
}

// InvokeResult represents the result of a Lambda invocation
type InvokeResult struct {
	StatusCode int    // HTTP status code from Lambda invocation (e.g., 200, 202)
	Payload    []byte // Raw JSON response payload from Lambda function
}

// NewClient creates a new Lambda client with the specified configuration
func NewClient(ctx context.Context, cfg Config) (*Client, error) {
	var opts []func(*config.LoadOptions) error

	// Enable SDK logging if verbose mode is on
	if cfg.Verbose {
		opts = append(opts, config.WithClientLogMode(aws.LogRequestWithBody|aws.LogResponseWithBody))
	}

	// Load AWS configuration using default credential chain
	awsCfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	// If role ARN is provided, assume the role
	if cfg.RoleARN != "" {
		// Validate role ARN format - support all AWS partitions (aws, aws-us-gov, aws-cn, etc.)
		if !strings.HasPrefix(cfg.RoleARN, arnPrefix) || !strings.Contains(cfg.RoleARN, arnIAMPattern) || !strings.Contains(cfg.RoleARN, arnRoleType) {
			return nil, fmt.Errorf("invalid role ARN format: must be arn:aws[-partition]:iam::ACCOUNT:role/NAME")
		}

		// Create STS client with base credentials
		stsClient := sts.NewFromConfig(awsCfg)

		// Create assume role provider with credential caching
		roleProvider := stscreds.NewAssumeRoleProvider(stsClient, cfg.RoleARN,
			func(o *stscreds.AssumeRoleOptions) {
				o.RoleSessionName = cfg.RoleSessionName
			},
		)

		// Replace config credentials with cached assumed role credentials
		awsCfg.Credentials = aws.NewCredentialsCache(roleProvider)

		if cfg.Verbose {
			log.Printf("Assuming IAM role: %s (session: %s)", cfg.RoleARN, cfg.RoleSessionName)
		}
	}

	client := &Client{
		svc:     lambda.NewFromConfig(awsCfg),
		verbose: cfg.Verbose,
	}

	return client, nil
}

// NewClientWithAPI creates a new Lambda client with a custom LambdaAPI implementation.
// This function is primarily used for testing with mock implementations.
func NewClientWithAPI(svc LambdaAPI, cfg Config) *Client {
	return &Client{
		svc:     svc,
		verbose: cfg.Verbose,
	}
}

// InvokeSync invokes a Lambda function synchronously (RequestResponse)
func (c *Client) InvokeSync(ctx context.Context, functionARN string, payload []byte) (*InvokeResult, error) {
	c.logf("Invoking Lambda synchronously: %s", functionARN)
	c.logf("Payload: %s", string(payload))

	input := &lambda.InvokeInput{
		FunctionName:   aws.String(functionARN),
		InvocationType: types.InvocationTypeRequestResponse,
		Payload:        payload,
	}

	output, err := c.svc.Invoke(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to invoke Lambda: %w", err)
	}

	c.logf("Lambda StatusCode: %d", output.StatusCode)
	if output.FunctionError != nil {
		c.logf("Lambda FunctionError: %s", *output.FunctionError)
	}

	// Check for function errors
	if output.FunctionError != nil {
		return &InvokeResult{
			StatusCode: int(output.StatusCode),
			Payload:    output.Payload,
		}, fmt.Errorf("lambda function error: %s", *output.FunctionError)
	}

	return &InvokeResult{
		StatusCode: int(output.StatusCode),
		Payload:    output.Payload,
	}, nil
}

// InvokeAsync invokes a Lambda function asynchronously (Event)
func (c *Client) InvokeAsync(ctx context.Context, functionARN string, payload []byte) (*InvokeResult, error) {
	c.logf("Invoking Lambda asynchronously: %s", functionARN)
	c.logf("Payload: %s", string(payload))

	input := &lambda.InvokeInput{
		FunctionName:   aws.String(functionARN),
		InvocationType: types.InvocationTypeEvent,
		Payload:        payload,
	}

	output, err := c.svc.Invoke(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to invoke Lambda asynchronously: %w", err)
	}

	c.logf("Lambda StatusCode: %d", output.StatusCode)

	// For async invocations, StatusCode 202 indicates successful queuing
	return &InvokeResult{
		StatusCode: int(output.StatusCode),
		Payload:    output.Payload,
	}, nil
}

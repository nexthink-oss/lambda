package lambda

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/lambda"
)

// LambdaAPI defines the interface for Lambda SDK operations.
// This interface abstracts the AWS Lambda client for testing purposes,
// following AWS SDK v2 best practices for unit testing.
type LambdaAPI interface {
	Invoke(ctx context.Context, params *lambda.InvokeInput,
		optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error)
}

// Compile-time verification that *lambda.Client implements LambdaAPI
var _ LambdaAPI = (*lambda.Client)(nil)

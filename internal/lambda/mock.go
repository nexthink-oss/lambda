package lambda

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/lambda"
)

// MockLambdaAPI is a mock implementation of LambdaAPI for testing.
// It allows tests to define custom behavior for Lambda Invoke operations.
type MockLambdaAPI struct {
	// InvokeFn is the function to call when Invoke is called.
	// If nil, Invoke returns a default empty response.
	InvokeFn func(ctx context.Context, params *lambda.InvokeInput,
		optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error)
}

// Invoke implements the LambdaAPI interface for testing.
func (m *MockLambdaAPI) Invoke(ctx context.Context, params *lambda.InvokeInput,
	optFns ...func(*lambda.Options)) (*lambda.InvokeOutput, error) {
	if m.InvokeFn != nil {
		return m.InvokeFn(ctx, params, optFns...)
	}
	// Default behavior: return empty successful response
	return &lambda.InvokeOutput{
		StatusCode: 200,
	}, nil
}

// Compile-time verification that MockLambdaAPI implements LambdaAPI
var _ LambdaAPI = (*MockLambdaAPI)(nil)

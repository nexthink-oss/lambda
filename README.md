# lambda

A simple, idiomatic Go CLI tool for triggering AWS Lambda functions with JSON output, for inclusion in distroless/minimal images.

## Features

- **AWS SDK v2**: Uses the standard AWS Go SDK v2 with default credential chain
- **Synchronous & Asynchronous**: Support for both RequestResponse and Event invocation types
- **Flexible Payload Input**: Accept JSON payload via flag, file path, or stdin
- **JSON Output**: All responses (success and errors) formatted as JSON
- **Environment Variable Configuration**: Configure all options via environment variables
- **jq Filtering**: Filter JSON output using jq expressions
- **Configuration Options**: Custom timeout and verbose logging
- **Idiomatic Go**: Built with Cobra CLI framework following Go best practices

## Installation

```bash
go install github.com/nexthink-oss/lambda@latest
```

Or build from source:

```bash
git clone https://github.com/nexthink-oss/lambda.git
cd lambda
go build -o lambda
```

## Usage

### Basic Syntax

```bash
lambda [flags] [function-arn]
```

The function ARN can be provided as an argument or via the `LAMBDA_FUNCTION_ARN` environment variable.

### Flags

- `--payload <json>`: JSON payload to send (inline JSON or file path)
- `--stdin`: Read payload from stdin
- `--async`: Use asynchronous invocation (Event type, default is RequestResponse)
- `--timeout <duration>`: Timeout for Lambda invocation (default: 5m)
- `-v, --verbose`: Enable verbose logging (outputs to stderr)
- `--jq <expression>`: jq expression to filter JSON output (e.g., `.payload`)

### Environment Variables

All flags can be configured via environment variables:

| Environment Variable | Description | Example |
|---------------------|-------------|---------|
| `LAMBDA_FUNCTION_ARN` | Target Lambda function ARN | `arn:aws:lambda:us-east-1:123456789012:function:my-function` |
| `LAMBDA_PAYLOAD` | JSON payload | `'{"key":"value"}'` |
| `LAMBDA_STDIN` | Read from stdin | `true` or `false` |
| `LAMBDA_ASYNC` | Async invocation | `true` or `false` |
| `LAMBDA_TIMEOUT` | Timeout duration | `5m`, `30s`, etc. |
| `LAMBDA_VERBOSE` | Verbose logging | `true` or `false` |
| `LAMBDA_JQ` | jq filter expression | `.payload`, `.status_code`, etc. |

**Priority**: Command-line flags > Environment variables > Defaults

### Examples

#### Synchronous Invocation with Inline Payload

```bash
lambda --payload '{"key":"value"}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Output:
```json
{
  "success": true,
  "status_code": 200,
  "payload": {
    "result": "success"
  },
  "function_arn": "arn:aws:lambda:us-east-1:123456789012:function:my-function"
}
```

#### Asynchronous Invocation

```bash
lambda --async --payload '{"key":"value"}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Output:
```json
{
  "success": true,
  "status_code": 202,
  "function_arn": "arn:aws:lambda:us-east-1:123456789012:function:my-function"
}
```

#### Read Payload from File

```bash
lambda --payload ./payload.json arn:aws:lambda:us-east-1:123456789012:function:my-function
```

#### Read Payload from Stdin

```bash
echo '{"key":"value"}' | lambda --stdin arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Or with heredoc:
```bash
lambda --stdin arn:aws:lambda:us-east-1:123456789012:function:my-function <<EOF
{
  "key": "value",
  "nested": {
    "data": true
  }
}
EOF
```

#### Enable Verbose Logging

```bash
lambda --verbose --payload '{"test":true}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Verbose output goes to stderr, JSON response to stdout.

#### Custom Timeout

```bash
lambda --timeout 30s --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

#### Empty Payload

If no payload is specified, an empty JSON object `{}` is sent:

```bash
lambda arn:aws:lambda:us-east-1:123456789012:function:my-function
```

### jq Filtering Examples

Filter the JSON output using jq expressions to extract specific fields:

#### Extract Only the Payload

```bash
lambda --jq '.payload' --payload '{"test":"data"}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Output:
```json
{
  "result": "success"
}
```

#### Extract Status Code

```bash
lambda --jq '.status_code' --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Output:
```json
200
```

#### Extract Nested Fields

```bash
lambda --jq '.payload.result' --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

Output:
```json
"success"
```

#### Combine with Environment Variables

```bash
export LAMBDA_JQ='.payload'
lambda --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

### Environment Variable Examples

#### Complete Configuration via Environment

```bash
export LAMBDA_FUNCTION_ARN="arn:aws:lambda:us-east-1:123456789012:function:my-function"
export LAMBDA_PAYLOAD='{"key":"value"}'
export LAMBDA_ASYNC=true
export LAMBDA_JQ='.status_code'

# Simply run without any arguments
lambda
```

#### Mix Environment Variables and Flags

```bash
export LAMBDA_FUNCTION_ARN="arn:aws:lambda:us-east-1:123456789012:function:my-function"
export LAMBDA_VERBOSE=true

# Override payload via flag
lambda --payload '{"override":"data"}'
```

#### CI/CD Integration

```bash
# Set in CI/CD environment
export LAMBDA_FUNCTION_ARN="${DEPLOY_LAMBDA_ARN}"
export LAMBDA_TIMEOUT="2m"

# Run tests
lambda --payload '{"test":"suite"}' --jq '.payload.success'
```

## Output Format

### Success Response

```json
{
  "success": true,
  "status_code": 200,
  "payload": {
    // Lambda function response
  },
  "function_arn": "arn:aws:lambda:us-east-1:123456789012:function:my-function"
}
```

### Error Response

```json
{
  "success": false,
  "error": "error message here",
  "function_arn": "arn:aws:lambda:us-east-1:123456789012:function:my-function"
}
```

### Lambda Function Error

When the Lambda function executes but returns an error:

```json
{
  "success": false,
  "status_code": 200,
  "payload": {
    "errorMessage": "Function error details",
    "errorType": "ErrorType"
  },
  "error": "Lambda function error: Unhandled",
  "function_arn": "arn:aws:lambda:us-east-1:123456789012:function:my-function"
}
```

## AWS Authentication

This tool uses the AWS SDK v2 default credential chain, which checks the following sources in order:

1. Environment variables (`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`)
2. Shared credentials file (`~/.aws/credentials`)
3. Shared configuration file (`~/.aws/config`)
4. IAM role for Amazon EC2
5. IAM role for Amazon ECS tasks
6. IAM role for AWS Lambda functions

Set your AWS credentials using any of these methods before using the tool.

### Example: Using Environment Variables

```bash
export AWS_ACCESS_KEY_ID=your_access_key
export AWS_SECRET_ACCESS_KEY=your_secret_key
export AWS_REGION=us-east-1

lambda --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

### Example: Using AWS Profile

```bash
export AWS_PROFILE=my-profile

lambda --payload '{}' arn:aws:lambda:us-east-1:123456789012:function:my-function
```

## Exit Codes

- `0`: Success
- `1`: Error (details in JSON output)

## Use Cases

### Integration Testing

```bash
#!/bin/bash
result=$(lambda --payload '{"test":"data"}' arn:aws:lambda:us-east-1:123456789012:function:test-function)
success=$(echo "$result" | jq -r '.success')

if [ "$success" == "true" ]; then
  echo "Test passed"
  exit 0
else
  echo "Test failed"
  exit 1
fi
```

### CI/CD Pipeline

```yaml
# .github/workflows/test.yml
- name: Trigger Lambda Test
  run: |
    lambda --payload '{"env":"staging"}' ${{ secrets.LAMBDA_ARN }} | jq
```

### Batch Processing

```bash
# Process multiple payloads
for payload in payloads/*.json; do
  lambda --payload "$payload" arn:aws:lambda:us-east-1:123456789012:function:batch-processor
done
```

### Async Fire-and-Forget

```bash
# Trigger Lambda without waiting for result
lambda --async --payload '{"notification":"sent"}' arn:aws:lambda:us-east-1:123456789012:function:notifier
```

## Development

### Build

```bash
go build -o lambda
```

### Run Tests

```bash
go test ./...
```

### Install Locally

```bash
go install
```

## Project Structure

```
lambda/
├── main.go                   # CLI entry point
├── cmd/
│   └── root.go              # Cobra root command with flags
├── internal/
│   ├── lambda/
│   │   └── client.go        # AWS Lambda client wrapper
│   └── output/
│       └── json.go          # JSON output formatting
├── go.mod
├── go.sum
└── README.md
```

## Requirements

- Go 1.25.4 or later
- AWS credentials configured
- Lambda function ARN with appropriate IAM permissions

## License

[Add your license here]

## Contributing

[Add contribution guidelines here]

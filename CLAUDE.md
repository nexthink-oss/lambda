# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

lambda is an idiomatic Go CLI tool for invoking AWS Lambda functions with standardized JSON output. It uses:

- AWS SDK v2 with the default credential chain
- Cobra for CLI structure with subcommands (root + invoke)
- Viper for configuration management with environment variable support
- gojq for JSON output filtering

### CLI Structure

The CLI uses a Cobra subcommand structure:

- **Root command** (`lambda`) - Entry point with default behavior
- **Invoke subcommand** (`lambda invoke`) - Lambda function invocation (also the default)

The invoke subcommand is the default when a function name or ARN is provided as the first argument:

```bash
# These are equivalent:
lambda invoke my-function
lambda my-function

# Full ARNs also supported:
lambda invoke arn:aws:lambda:us-east-1:123456789012:function:my-function
lambda arn:aws:lambda:us-east-1:123456789012:function:my-function
```

### Function Identifier Support

The tool supports multiple function identifier formats:

- **Function name**: `my-function` (simplest, most common)
- **Name with qualifier**: `my-function:prod`, `my-function:$LATEST`, `my-function:42`
- **Full ARN**: `arn:aws:lambda:us-east-1:123456789012:function:my-function`
- **Partial ARN**: `123456789012:function:my-function`

When using function names (without full ARN), AWS automatically resolves:

- **Account ID**: Implicitly determined from your AWS credentials (server-side)
- **Region**: From `AWS_REGION` environment variable or `~/.aws/config`
- **Partition**: Determined from the region (e.g., `aws`, `aws-cn`, `aws-us-gov`)

This works seamlessly with credential management tools like `aws-vault`.

### IAM Role Assumption

The tool supports assuming an IAM role after loading default credentials and before invoking Lambda functions.

**Use Cases:**

- Cross-account Lambda invocation
- Temporary privilege elevation
- Compliance with least-privilege access patterns
- Audit trail via session names in CloudTrail

**Configuration:**

- Flag: `--role-arn arn:aws:iam::ACCOUNT:role/NAME`
- Environment: `LAMBDA_ROLE_ARN`
- Session Name: `--role-session-name` (default: `lambda-cli`, env: `LAMBDA_ROLE_SESSION_NAME`)

**Requirements:**

- Base credentials must have `sts:AssumeRole` permission for the target role
- Role must have trust policy allowing your principal to assume it
- Role must have `lambda:InvokeFunction` permission for the target function

**Credential Flow:**

1. Load default credentials via AWS SDK credential chain
2. If `--role-arn` specified, create STS client with base credentials
3. Call STS AssumeRole to get temporary credentials
4. Cache assumed role credentials (automatic by AWS SDK)
5. Create Lambda client with assumed role credentials
6. Invoke Lambda function (credentials retrieved from cache on demand)

**ARN Validation:**

The tool validates role ARN format before making STS calls. ARN must match pattern: `arn:aws:iam::ACCOUNT:role/NAME`

**Error Handling:**

- Invalid ARN format: Immediate validation error before STS call
- AssumeRole failure: STS error on first Lambda invocation attempt
- Missing permissions: AccessDenied from STS or Lambda service

### Logging and Verbosity

The tool uses Go's structured logging (`log/slog`) with configurable verbosity levels.

**Verbosity Control:**

- No flags (default): WARN level - only warnings and errors
- `-v` or `--verbosity` (once): INFO level - operational information
- `-vv` or `--verbosity` (twice or more): DEBUG level - detailed debugging including AWS SDK calls
- `-q` or `--quiet`: ERROR level only - silence all non-error output

**Log Format:**

- `--log-format text` (default): Human-readable text output to stderr
- `--log-format json`: Structured JSON output to stderr for log aggregation

**Environment Variables:**

- `LAMBDA_VERBOSITY`: Set to count for verbosity (e.g., "1" for INFO, "2" for DEBUG)
- `LAMBDA_QUIET`: Set to "true" for error-only logging
- `LAMBDA_LOG_FORMAT`: Set to "text" or "json"
- `LAMBDA_LOG_FILE`: Set to file path to redirect logs to file instead of stderr

**Implementation Details:**

- Logger initialized in `PersistentPreRun` on root command
- Stored in context using `contextKey` pattern for subcommand access
- AWS SDK logging automatically enabled at DEBUG level (`-vv`)
- Logs output to stderr by default, or to file if `--log-file` specified
- File mode: `os.O_CREATE|os.O_WRONLY|os.O_APPEND` (append to existing file)
- JSON responses always to stdout (separation of concerns)

**Log Level Resolution Priority:**

1. `--quiet` flag (ERROR only) - highest priority
2. `--verbosity` count (WARN → INFO → DEBUG)
3. Default (WARN) if no flags specified

**Examples:**

```bash
# Default warning level
./lambda my-function

# Info level - see invocation events
./lambda -v my-function

# Debug level - see AWS SDK requests/responses
./lambda -vv my-function

# Quiet mode - errors only
./lambda -q my-function

# JSON structured logging
./lambda -v my-function --log-format json

# Via environment
export LAMBDA_VERBOSITY=2
./lambda my-function  # Debug level

# Write logs to file (appends to existing file)
./lambda -v my-function --log-file=/tmp/lambda.log

# JSON logs to file
./lambda -vv my-function --log-file=/tmp/lambda.log --log-format=json

# Tee behavior using shell redirection
./lambda -v my-function 2>&1 | tee lambda.log
```

## Essential Commands

### Build and Run

```bash
# Build the binary
go build -o lambda

# Run directly without building
go run main.go [flags] <function-arn>

# Install to $GOPATH/bin
go install
```

### Testing and Quality

```bash
# Run all tests
go test ./...

# Format and vet code
go fmt ./...
go vet ./...

# Tidy dependencies
go mod tidy
```

### Manual Testing

```bash
# Test with function name (simplest form - requires AWS credentials and region configured)
./lambda invoke my-function
./lambda my-function

# Test with inline payload
./lambda invoke my-function --payload '{"key":"value"}'

# Test with function name and qualifier
./lambda invoke my-function:prod --payload '{"key":"value"}'

# Test with aws-vault credential management
aws-vault exec dev-profile -- ./lambda invoke my-function

# Test with role assumption
./lambda invoke my-function --role-arn arn:aws:iam::123456789012:role/LambdaInvoker

# Test cross-account with role assumption
./lambda invoke my-function --role-arn arn:aws:iam::999999999999:role/CrossAccountRole

# Test role assumption with verbose mode (should log role assumption)
./lambda invoke my-function --role-arn arn:aws:iam::123456789012:role/TestRole -v

# Test with invalid role ARN format (should fail immediately)
./lambda invoke my-function --role-arn "invalid-arn"

# Test with full ARN (still supported)
./lambda invoke arn:aws:lambda:us-east-1:123456789012:function:my-function --payload '{}'

# Test JSON validation (should fail gracefully)
./lambda invoke my-function --payload 'invalid json'

# Test jq filtering
./lambda invoke my-function --jq '.payload' --payload '{"result":"data"}'

# Test environment variables with function name
export LAMBDA_FUNCTION_ARN="my-function"
export LAMBDA_PAYLOAD='{"test":true}'
./lambda

# Test environment variables with full ARN (still supported)
export LAMBDA_FUNCTION_ARN="arn:aws:lambda:us-east-1:123456789012:function:my-function"
./lambda

# Test role assumption via environment variable
export LAMBDA_ROLE_ARN="arn:aws:iam::123456789012:role/LambdaRole"
./lambda my-function

# Test help output
./lambda --help
./lambda invoke --help
```

## Architecture

### Four-Layer Design

1. **CLI Layer (`cmd/`)**
   - **Root Command** (`cmd/root.go`): Entry point with default subcommand routing and logger initialization
     - Defines persistent flags for all subcommands (verbosity, quiet, log-format, log-file, etc.)
     - `PersistentPreRun` initializes slog logger based on verbosity and output configuration
     - Logger stored in context for subcommand access via `getLogger(cmd)`
     - Helper functions: `resolveLogLevel()`, `createLogger()`, `getLogger()`
     - Uses local logger variables with `logger.With()` for DRY structured logging
     - File handle management: Opens log file with append mode, stores in package-level variable for program lifetime
   - **Invoke Subcommand** (`cmd/invoke.go`): Lambda invocation functionality
     - Cobra command definition inheriting persistent flags from root
     - Viper configuration management: flags > env vars > defaults
     - Retrieves logger from context for use in Lambda client
     - Function identifier can be from args or `LAMBDA_FUNCTION_ARN` env var
     - Supports function names, qualified names, partial ARNs, and full ARNs
     - Input validation and payload retrieval from multiple sources (inline, file, stdin)
     - Orchestrates Lambda invocation and output formatting
     - Key function: `getPayload()` handles three input methods with conflict detection
     - Early jq expression validation before Lambda invocation

2. **Configuration Layer (Viper)**
   - Environment variable support with `LAMBDA_` prefix for flags
   - `LAMBDA_FUNCTION_ARN` accepts function names or ARNs (name is misleading but kept for backwards compatibility)
   - Automatic binding of flags to environment variables
   - Priority: CLI flags > Environment variables > Defaults

3. **AWS Client Layer (`internal/lambda/client.go`)**
   - Wraps AWS SDK v2 Lambda client with structured logging
   - Implements two invocation strategies: `InvokeSync()` (RequestResponse) and `InvokeAsync()` (Event)
   - Handles AWS credential chain via `config.LoadDefaultConfig()`
   - Uses slog for structured logging with context (function ARN, status codes, etc.)
   - Employs local logger variables with `logger.With()` for DRY code and efficient context propagation
   - Automatically enables AWS SDK debug logging when logger at DEBUG level
   - Provides `newAWSLogger()` adapter to bridge slog with AWS SDK's smithy-go logging
   - Returns normalized `InvokeResult` struct abstracting AWS response details

4. **Output Layer (`internal/output/json.go`)**
   - Standardized JSON response format for all outcomes (success and errors)
   - `ApplyJQ()` applies jq filtering using gojq library
   - `PrintWithJQ()` applies optional jq filter before output
   - `PrintErrorWithMessage()` prints filtered JSON to stdout + human error to stderr
   - All JSON to stdout, error messages to stderr, exit codes: 0 (success) / 1 (error)

### Data Flow

```
User Input (Flags/Env Vars) → Viper Config → Validation (incl. jq) → getPayload() → NewClient() → InvokeSync/Async() → ApplyJQ() → JSON stdout
```

### Key Design Decisions

**Input Flexibility**: `getPayload()` in `cmd/invoke.go` handles three mutually-exclusive input methods:

- `--payload` flag: inline JSON or file path (auto-detected via `os.Stat()`)
- `--stdin` flag: reads from stdin
- No flag: defaults to empty JSON object `{}`

**Error Wrapping**: All errors use `fmt.Errorf("context: %w", err)` to preserve error chains while adding context.

**Context Management**: Timeout enforcement via `context.WithTimeout()` throughout the invocation chain.

**JSON Output Contract**: The `output.Response` struct defines the standard output format:

```json
{
  "success": bool,
  "status_code": int,
  "payload": json,
  "error": string,
  "function_arn": string
}
```

## Code Patterns

### AWS SDK v2 Patterns

- Use `config.LoadDefaultConfig(ctx, options...)` with functional options
- Enable SDK logging conditionally: Check `logger.Enabled(ctx, slog.LevelDebug)` before adding logging options
- When debug enabled: `config.WithClientLogMode(aws.LogRequestWithBody|aws.LogResponseWithBody)` and `config.WithLogger()`
- Bridge slog to AWS SDK: Create adapter implementing `smithy-go/logging.LoggerFunc`
- Use AWS helpers: `aws.String()` for pointer conversion
- Check `output.FunctionError` field separately from HTTP status codes
- Function names are automatically resolved by AWS Lambda API:
  - Account ID: Implicitly determined from credentials (server-side)
  - Region: From AWS config loaded via `config.LoadDefaultConfig`
  - When using full ARNs, region is extracted from the ARN by AWS SDK

### Cobra CLI Patterns

- Define flags in `init()` function
- Set `SilenceUsage` and `SilenceErrors` for custom error handling
- Use `RunE` (not `Run`) to return errors properly
- Validate inputs early before expensive operations

### Error Handling

- Return early on errors
- Wrap errors with context: `fmt.Errorf("failed to X: %w", err)`
- Use `output.PrintError()` for all error exits (ensures JSON output + exit code 1)

### Stdout/Stderr Separation

- All JSON output → stdout (machine-readable)
- All logs → stderr (controlled by verbosity flags: `-v`, `-vv`, `-q`)
- Structured logging uses slog with text or JSON format
- Log levels: ERROR (quiet), WARN (default), INFO (-v), DEBUG (-vv)

## Testing Approach

The codebase uses table-driven tests with mock implementations:

1. **Unit Tests**:
   - `cmd/root_test.go`: Tests command structure, flag definitions, and inheritance
   - `cmd/invoke_test.go`: Tests invocation logic (when implemented)
   - `internal/lambda/client_test.go`: Tests Lambda client with mock AWS API
   - `internal/output/json_test.go`: Tests JSON formatting and jq filtering

2. **Mock AWS Client**:
   - `MockLambdaAPI` interface implementation for testing without AWS calls
   - Mock functions injected via `NewClientWithAPI()` test constructor
   - Tests verify invocation types (RequestResponse vs Event)

3. **Logger in Tests**:
   - Helper function `testLogger(level)` creates test loggers
   - All test configs must include `Logger: testLogger(slog.LevelWarn)` or appropriate level
   - Never create `Config{}` with nil logger - causes nil pointer panics

4. **Table-Driven Tests**:
   - All test files use Go's table-driven pattern for comprehensive scenario coverage
   - Test cases include success paths, error conditions, edge cases, and boundary conditions

5. **Integration Tests**: Manual testing against actual Lambda functions (see Manual Testing section)

## Common Modification Scenarios

### Adding New Flags

1. Declare variable in `cmd/root.go` (e.g., `var newFlag string`)
2. Add flag in `init()`: `rootCmd.Flags().StringVar(&newFlag, "flag-name", "default", "description")`
3. Use flag in `runLambdaTrigger()` function
4. Update help text in `rootCmd.Long`

### Modifying Output Format

1. Update `output.Response` struct in `internal/output/json.go`
2. Add JSON struct tags: `` `json:"field_name,omitempty"` ``
3. Update `PrintSuccess()` or `PrintError()` accordingly

### Adding Invocation Types

1. Add new method to `internal/lambda/client.go` (e.g., `InvokeDryRun()`)
2. Use appropriate `types.InvocationType` constant from AWS SDK
3. Add corresponding flag in `cmd/root.go`
4. Update `runLambdaTrigger()` to route to new method

### Environment Variable Configuration

**Naming Convention**:

- All variables: `LAMBDA_<FLAG_NAME>` (e.g., `LAMBDA_PAYLOAD`, `LAMBDA_ASYNC`)
- Function identifier: `LAMBDA_FUNCTION_ARN` (accepts function names or full ARNs; name is historical)

**Priority Order**: CLI flags > Environment variables > Default values

**Viper Integration**:

- `viper.SetEnvPrefix("LAMBDA")` sets prefix for all flag bindings
- `viper.AutomaticEnv()` enables automatic env var lookup
- `viper.BindEnv("function_arn", "LAMBDA_FUNCTION_ARN")` binds function identifier

**AWS Context for Function Names**:
When using function names (not full ARNs), AWS context is resolved from:

- `AWS_REGION` or `AWS_DEFAULT_REGION`: Region configuration
- AWS credentials (from environment, `~/.aws/credentials`, or credential providers like aws-vault)
- Account ID is implicit in the credentials and resolved server-side by AWS
- All flags bound to Viper with `viper.BindPFlag()`

### jq Filtering Pipeline

**Implementation**: Uses `github.com/itchyny/gojq` (pure Go jq)

**Flow**:

1. Validate jq expression early (before Lambda invocation)
2. Marshal Response struct to JSON
3. Apply jq filter via `gojq.Parse()` and `query.Run()`
4. Return filtered JSON or error

**Error Handling**:

- Invalid jq expression: Error before Lambda invocation
- jq returns null/empty: Output as-is (valid jq behavior)
- Lambda error + jq: Filter error JSON (stdout) + human message (stderr)

## Dependencies

- `github.com/spf13/cobra` - CLI framework
- `github.com/spf13/viper` - Configuration management with env var support
- `github.com/aws/aws-sdk-go-v2/config` - AWS configuration and credential chain
- `github.com/aws/aws-sdk-go-v2/service/lambda` - Lambda service client
- `github.com/itchyny/gojq` - Pure Go jq implementation for JSON filtering

Update dependencies with `go get -u ./...` and verify with `go mod verify`.

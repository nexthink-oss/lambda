package cmd

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// contextKey is used for storing values in context
type contextKey string

const (
	loggerKey    contextKey = "logger"
	outWriterKey contextKey = "outWriter"
)

// logFileHandle stores the open log file handle for the program's lifetime
var logFileHandle *os.File

// outFileHandle stores the open output file handle for the program's lifetime
var outFileHandle *os.File

// NewRootCmd creates and returns the root cobra command
func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "lambda",
		Short: "AWS Lambda CLI tool",
		Long: `lambda is a CLI tool for invoking AWS Lambda functions.

It uses the AWS SDK v2 with the default credential chain to authenticate,
and returns Lambda execution results in JSON format.

Function identifiers can be simple names (my-function) or full ARNs. When using
function names, AWS automatically resolves the account ID from your credentials
and the region from your AWS configuration. This works seamlessly with aws-vault
and other credential management tools.

Role Assumption:
Use --role-arn to assume an IAM role before invoking Lambda. This is useful for
cross-account access or when you need elevated permissions. The base credentials
must have sts:AssumeRole permission, and the role must trust your principal.

Use 'lambda invoke' to invoke Lambda functions, or simply 'lambda <function-name>'
as a shortcut for the invoke command.

Examples:
  lambda my-function
  lambda invoke my-function:prod --payload '{"key":"value"}'
  lambda my-function --role-arn arn:aws:iam::123456789012:role/LambdaInvoker
  aws-vault exec dev-profile -- lambda my-function`,
		SilenceUsage:  true,
		SilenceErrors: true,

		// Initialize logger and output writer before any command runs
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			logger, err := createLogger()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}

			// Create output writer
			outWriter, err := createOutputWriter()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}

			ctx := context.WithValue(cmd.Context(), loggerKey, logger)
			ctx = context.WithValue(ctx, outWriterKey, outWriter)
			cmd.SetContext(ctx)
		},

		// Clean up file handles after command execution
		PersistentPostRun: func(cmd *cobra.Command, args []string) {
			logger := getLogger(cmd)
			if logFileHandle != nil {
				if err := logFileHandle.Close(); err != nil {
					logger.Warn("Failed to close log file", slog.String("error", err.Error()))
				}
			}
			if outFileHandle != nil {
				if err := outFileHandle.Close(); err != nil {
					logger.Warn("Failed to close output file", slog.String("error", err.Error()))
				}
			}
		},

		RunE: runInvoke,
	}

	// Add persistent flags (available to all subcommands and root shortcut)
	var verbosityCount int
	cmd.PersistentFlags().CountVarP(&verbosityCount, "verbosity", "v", "Increase verbosity (-v=info, -vv=debug)")
	cmd.PersistentFlags().BoolP("quiet", "q", false, "Quiet mode (errors only)")
	cmd.PersistentFlags().String("payload", "", "JSON payload to send to Lambda (can be inline JSON or path to file)")
	cmd.PersistentFlags().Bool("stdin", false, "Read payload from stdin")
	cmd.PersistentFlags().Bool("async", false, "Use asynchronous invocation (Event type)")
	cmd.PersistentFlags().Duration("timeout", 5*time.Minute, "Timeout for Lambda invocation")
	cmd.PersistentFlags().String("jq", "", "jq expression to filter JSON output (e.g., '.payload')")
	cmd.PersistentFlags().String("role-arn", "", "IAM role ARN to assume before invoking Lambda")
	cmd.PersistentFlags().String("role-session-name", "lambda-cli", "Session name for assumed role (appears in CloudTrail)")
	cmd.PersistentFlags().String("log-format", "text", "Log format (text, json)")
	cmd.PersistentFlags().String("log-file", "", "Write logs to file instead of stderr")
	cmd.PersistentFlags().String("out-file", "", "Write JSON output to file instead of stdout")
	cmd.PersistentFlags().Bool("append", false, "Append to output file instead of overwriting (requires --out-file)")
	cmd.PersistentFlags().Bool("raw", false, "Send payload as raw bytes (no JSON validation)")
	cmd.PersistentFlags().Bool("jsonl", false, "Treat stdin as JSONL format (one invocation per line)")
	cmd.PersistentFlags().Int("parallel", 1, "Number of parallel workers for JSONL processing")

	// Configure Viper
	viper.SetEnvPrefix("LAMBDA")
	viper.AutomaticEnv()
	_ = viper.BindEnv("function_arn", "LAMBDA_FUNCTION_ARN")

	// Bind all persistent flags to Viper programmatically
	// Map flag names to their Viper keys (converts hyphenated names to underscores)
	flagBindings := map[string]string{
		"payload":           "payload",
		"stdin":             "stdin",
		"async":             "async",
		"timeout":           "timeout",
		"jq":                "jq",
		"role-arn":          "role_arn",
		"role-session-name": "role_session_name",
		"verbosity":         "verbosity",
		"quiet":             "quiet",
		"log-format":        "log_format",
		"log-file":          "log_file",
		"out-file":          "out_file",
		"append":            "append",
		"raw":               "raw",
		"jsonl":             "jsonl",
		"parallel":          "parallel",
	}

	for flagName, viperKey := range flagBindings {
		if flag := cmd.PersistentFlags().Lookup(flagName); flag != nil {
			_ = viper.BindPFlag(viperKey, flag)
		}
	}

	// Add subcommands
	cmd.AddCommand(NewInvokeCmd())

	return cmd
}

// resolveLogLevel determines the log level based on flags and environment variables
func resolveLogLevel() slog.Level {
	// Quiet takes precedence
	if viper.GetBool("quiet") {
		return slog.LevelError
	}

	// Map verbosity count to log level
	count := viper.GetInt("verbosity")
	switch {
	case count >= 2:
		return slog.LevelDebug
	case count == 1:
		return slog.LevelInfo
	default:
		return slog.LevelWarn
	}
}

// createLogger creates a new slog logger based on configuration
func createLogger() (*slog.Logger, error) {
	level := resolveLogLevel()
	opts := &slog.HandlerOptions{
		Level: level,
	}

	// Determine output writer (stderr or file)
	var writer io.Writer = os.Stderr

	if logFile := viper.GetString("log_file"); logFile != "" {
		file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
		if err != nil {
			return nil, fmt.Errorf("failed to open log file %s: %w", logFile, err)
		}
		logFileHandle = file // Store for program lifetime
		writer = file
	}

	// Apply log format to the selected writer
	format := viper.GetString("log_format")
	var handler slog.Handler
	switch format {
	case "json":
		handler = slog.NewJSONHandler(writer, opts)
	default:
		handler = slog.NewTextHandler(writer, opts)
	}

	return slog.New(handler), nil
}

// getLogger retrieves the logger from the command context
func getLogger(cmd *cobra.Command) *slog.Logger {
	ctx := cmd.Context()
	if logger, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return logger
	}
	// Fallback: create a default logger if not in context
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	}))
}

// createOutputWriter creates the output writer based on configuration
func createOutputWriter() (io.Writer, error) {
	outFile := viper.GetString("out_file")
	if outFile == "" {
		return os.Stdout, nil
	}

	// Determine file mode (overwrite by default, append if flag set)
	mode := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if viper.GetBool("append") {
		mode = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}

	file, err := os.OpenFile(outFile, mode, 0666)
	if err != nil {
		return nil, fmt.Errorf("failed to open output file %s: %w", outFile, err)
	}

	outFileHandle = file // Store for program lifetime
	return file, nil
}

// getOutputWriter retrieves the output writer from the command context
func getOutputWriter(cmd *cobra.Command) io.Writer {
	ctx := cmd.Context()
	if writer, ok := ctx.Value(outWriterKey).(io.Writer); ok {
		return writer
	}
	// Fallback to stdout if not in context
	return os.Stdout
}

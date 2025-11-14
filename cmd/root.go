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

const loggerKey contextKey = "logger"

// logFileHandle stores the open log file handle for the program's lifetime
var logFileHandle *os.File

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

		// Initialize logger before any command runs
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			logger, err := createLogger()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
			if logFileHandle != nil {
				defer logFileHandle.Close()
			}
			ctx := context.WithValue(cmd.Context(), loggerKey, logger)
			cmd.SetContext(ctx)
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

	// Configure Viper
	viper.SetEnvPrefix("LAMBDA")
	viper.AutomaticEnv()
	_ = viper.BindEnv("function_arn", "LAMBDA_FUNCTION_ARN")

	// Bind all persistent flags to Viper
	_ = viper.BindPFlag("payload", cmd.PersistentFlags().Lookup("payload"))
	_ = viper.BindPFlag("stdin", cmd.PersistentFlags().Lookup("stdin"))
	_ = viper.BindPFlag("async", cmd.PersistentFlags().Lookup("async"))
	_ = viper.BindPFlag("timeout", cmd.PersistentFlags().Lookup("timeout"))
	_ = viper.BindPFlag("jq", cmd.PersistentFlags().Lookup("jq"))
	_ = viper.BindPFlag("role_arn", cmd.PersistentFlags().Lookup("role-arn"))
	_ = viper.BindPFlag("role_session_name", cmd.PersistentFlags().Lookup("role-session-name"))
	_ = viper.BindPFlag("verbosity", cmd.PersistentFlags().Lookup("verbosity"))
	_ = viper.BindPFlag("quiet", cmd.PersistentFlags().Lookup("quiet"))
	_ = viper.BindPFlag("log_format", cmd.PersistentFlags().Lookup("log-format"))
	_ = viper.BindPFlag("log_file", cmd.PersistentFlags().Lookup("log-file"))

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
		logFileHandle = file  // Store for program lifetime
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

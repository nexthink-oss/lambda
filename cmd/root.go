package cmd

import (
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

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
		RunE:          runInvoke,
	}

	// Add persistent flags (available to all subcommands and root shortcut)
	cmd.PersistentFlags().String("payload", "", "JSON payload to send to Lambda (can be inline JSON or path to file)")
	cmd.PersistentFlags().Bool("stdin", false, "Read payload from stdin")
	cmd.PersistentFlags().Bool("async", false, "Use asynchronous invocation (Event type)")
	cmd.PersistentFlags().Duration("timeout", 5*time.Minute, "Timeout for Lambda invocation")
	cmd.PersistentFlags().String("jq", "", "jq expression to filter JSON output (e.g., '.payload')")
	cmd.PersistentFlags().String("role-arn", "", "IAM role ARN to assume before invoking Lambda")
	cmd.PersistentFlags().String("role-session-name", "lambda-cli", "Session name for assumed role (appears in CloudTrail)")
	cmd.PersistentFlags().BoolP("verbose", "v", false, "Enable verbose logging")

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
	_ = viper.BindPFlag("verbose", cmd.PersistentFlags().Lookup("verbose"))

	// Add subcommands
	cmd.AddCommand(NewInvokeCmd())

	return cmd
}

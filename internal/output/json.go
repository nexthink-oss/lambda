package output

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/itchyny/gojq"
)

// Response represents the standardized JSON output structure
type Response struct {
	Success     bool            `json:"success"`
	StatusCode  int             `json:"status_code,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	Error       string          `json:"error,omitempty"`
	FunctionARN string          `json:"function_arn"`
}

// PrintJSON outputs the response as formatted JSON to stdout
func PrintJSON(resp Response) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(resp)
}

// PrintError outputs an error as JSON
// Returns the error response that was printed for testing purposes.
func PrintError(functionARN, errorMsg string) error {
	resp := Response{
		Success:     false,
		Error:       errorMsg,
		FunctionARN: functionARN,
	}
	if err := PrintJSON(resp); err != nil {
		fmt.Fprintf(os.Stderr, "failed to encode error response: %v\n", err)
		return err
	}
	return fmt.Errorf("%s", errorMsg)
}

// PrintSuccess outputs a successful response as JSON
func PrintSuccess(functionARN string, statusCode int, payload []byte) error {
	resp := Response{
		Success:     true,
		StatusCode:  statusCode,
		Payload:     payload,
		FunctionARN: functionARN,
	}
	return PrintJSON(resp)
}

// ApplyJQ applies a jq expression to filter JSON output
func ApplyJQ(data []byte, jqExpr string) ([]byte, error) {
	if jqExpr == "" {
		return data, nil
	}

	// Parse the jq expression
	query, err := gojq.Parse(jqExpr)
	if err != nil {
		return nil, fmt.Errorf("invalid jq expression: %w", err)
	}

	// Unmarshal the input JSON
	var input interface{}
	if err := json.Unmarshal(data, &input); err != nil {
		return nil, fmt.Errorf("failed to parse JSON for jq: %w", err)
	}

	// Run the jq query
	iter := query.Run(input)
	v, ok := iter.Next()
	if !ok {
		return []byte("null"), nil
	}
	if err, ok := v.(error); ok {
		return nil, fmt.Errorf("jq execution error: %w", err)
	}

	// Marshal the result back to JSON
	result, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal jq result: %w", err)
	}

	return result, nil
}

// PrintWithJQ outputs JSON response with optional jq filtering
func PrintWithJQ(resp Response, jqExpr string) error {
	// First marshal the response to JSON
	data, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("failed to marshal response: %w", err)
	}

	// Apply jq filter if provided
	filtered, err := ApplyJQ(data, jqExpr)
	if err != nil {
		return err
	}

	// Print the filtered result
	fmt.Println(string(filtered))
	return nil
}

// PrintErrorWithMessage outputs error as JSON (possibly filtered) and human message to stderr
// Returns the error for the caller to handle (e.g., exit with appropriate code).
func PrintErrorWithMessage(functionARN, errorMsg, jqExpr string) error {
	resp := Response{
		Success:     false,
		Error:       errorMsg,
		FunctionARN: functionARN,
	}

	// Print JSON to stdout (possibly filtered)
	if err := PrintWithJQ(resp, jqExpr); err != nil {
		fmt.Fprintf(os.Stderr, "failed to encode error response: %v\n", err)
		return err
	}

	// Print human-readable error to stderr
	fmt.Fprintf(os.Stderr, "Error: %s\n", errorMsg)

	return fmt.Errorf("%s", errorMsg)
}

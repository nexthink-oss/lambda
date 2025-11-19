package output

import (
	"encoding/json"
	"fmt"
	"io"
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
	LineNumber  int             `json:"line_number,omitempty"`
}

// PrintJSON outputs the response as formatted JSON to the provided writer
func PrintJSON(w io.Writer, resp Response) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(resp)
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
	var input any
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

// PrintWithJQ outputs JSON response with optional jq filtering to the provided writer
func PrintWithJQ(w io.Writer, resp Response, jqExpr string) error {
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
	_, err = fmt.Fprintln(w, string(filtered))
	return err
}

// PrintErrorWithMessage outputs error as JSON (possibly filtered) to the writer and human message to stderr
// Returns the error for the caller to handle (e.g., exit with appropriate code).
func PrintErrorWithMessage(w io.Writer, functionARN, errorMsg, jqExpr string) error {
	resp := Response{
		Success:     false,
		Error:       errorMsg,
		FunctionARN: functionARN,
	}

	// Print JSON to output writer (possibly filtered)
	if err := PrintWithJQ(w, resp, jqExpr); err != nil {
		fmt.Fprintf(os.Stderr, "failed to encode error response: %v\n", err)
		return err
	}

	// Print human-readable error to stderr
	fmt.Fprintf(os.Stderr, "Error: %s\n", errorMsg)

	return fmt.Errorf("%s", errorMsg)
}

// applyJQWithFallback applies jq filter to data, falling back to original data on error
func applyJQWithFallback(data []byte, jqExpr string) []byte {
	if jqExpr == "" {
		return data
	}

	filtered, err := ApplyJQ(data, jqExpr)
	if err != nil {
		return data // Fall back to unfiltered on error
	}
	return filtered
}

// PrintJSONLResults outputs multiple JSONL results, one per line to the provided writer
func PrintJSONLResults(w io.Writer, results []Response, jqExpr string) error {
	hasErrors := false

	for _, resp := range results {
		// Marshal to JSON
		data, err := json.Marshal(resp)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to marshal response for line %d: %v\n", resp.LineNumber, err)
			hasErrors = true
			continue
		}

		// Apply jq filter if provided (with fallback to unfiltered)
		output := applyJQWithFallback(data, jqExpr)

		// Print to output writer (one line per result)
		if _, err := fmt.Fprintln(w, string(output)); err != nil {
			fmt.Fprintf(os.Stderr, "failed to write output for line %d: %v\n", resp.LineNumber, err)
			hasErrors = true
			continue
		}

		// Track errors
		if !resp.Success {
			hasErrors = true
		}
	}

	// Return error if any invocation failed
	if hasErrors {
		return fmt.Errorf("one or more invocations failed")
	}

	return nil
}

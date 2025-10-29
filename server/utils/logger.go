// Package utils - Structured Logging
//
// This file sets up structured logging with stack trace support.
//
// Why structured logging?
// Traditional logging: "Error: failed to connect, user: john, ip: 192.168.1.1"
// Structured logging: {"level":"error","msg":"failed to connect","user":"john","ip":"192.168.1.1"}
//
// Benefits:
// - Machine-parseable (log aggregation tools like ELK, Splunk can query it)
// - Consistent format across the application
// - Easy to filter and search
//
// Why slog?
// slog is Go's official structured logging package (added in Go 1.21).
// Before slog, people used third-party libraries like zap or logrus.
package utils

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/mdobak/go-xerrors"
)

// stackFrame represents a single frame in a stack trace.
//
// When an error occurs, we want to know:
// - Which function it happened in
// - Which file and line number
//
// This struct is serialized to JSON for log output.
type stackFrame struct {
	Func   string `json:"func"`   // Function name (e.g., "handleSongDownload")
	Source string `json:"source"` // File path (e.g., "handlers/socket.go")
	Line   int    `json:"line"`   // Line number where error occurred
}

// replaceAttr customizes how log attributes are formatted.
//
// This function is called for every attribute in a log entry.
// We use it to add stack traces to error objects.
//
// Why customize?
// By default, slog just calls err.Error() which only gives the error message.
// We want the full stack trace to debug where the error originated.
//
// The underscore parameter:
// The first parameter ([]string) is the attribute path, but we don't need it,
// so we use _ to ignore it.
func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	// Check if this attribute is an error
	switch a.Value.Kind() {
	case slog.KindAny:
		// Type assertion: check if the value is an error
		switch v := a.Value.Any().(type) {
		case error:
			// Replace the error with our formatted version (includes stack trace)
			a.Value = fmtErr(v)
		}
	}
	return a
}

// marshalStack extracts stack frames from an error.
//
// xerrors.StackTrace() returns the call stack where the error was created.
// We convert it to our stackFrame format for JSON serialization.
//
// Why extract stack traces?
// When debugging, you need to know the exact path the code took to reach
// the error. Stack traces show the chain of function calls.
func marshalStack(err error) []stackFrame {
	// Get stack trace from xerrors-wrapped error
	trace := xerrors.StackTrace(err)

	if len(trace) == 0 {
		return nil
	}

	frames := trace.Frames()
	s := make([]stackFrame, len(frames))

	for i, v := range frames {
		// Extract just the filename and parent directory (not full path)
		// Example: "/home/user/project/server/handlers/socket.go" → "handlers/socket.go"
		f := stackFrame{
			Source: filepath.Join(
				filepath.Base(filepath.Dir(v.File)),
				filepath.Base(v.File),
			),
			Func: filepath.Base(v.Function),
			Line: v.Line,
		}
		s[i] = f
	}

	return s
}

// fmtErr formats an error with its stack trace for logging.
//
// Output format:
//
//	{
//	  "msg": "failed to connect to database",
//	  "trace": [
//	    {"func": "NewDBClient", "source": "db/client.go", "line": 42},
//	    {"func": "handleTotalSongs", "source": "handlers/socket.go", "line": 15}
//	  ]
//	}
//
// Why GroupValue?
// slog.GroupValue creates a nested object in the JSON output.
// This keeps error details organized and separate from other log fields.
func fmtErr(err error) slog.Value {
	var groupValues []slog.Attr

	// Add error message
	groupValues = append(groupValues, slog.String("msg", err.Error()))

	// Add stack trace if available
	frames := marshalStack(err)
	if frames != nil {
		groupValues = append(groupValues,
			slog.Any("trace", frames),
		)
	}

	return slog.GroupValue(groupValues...)
}

// GetLogger creates a configured logger instance.
//
// This is the main entry point for getting a logger in the application.
// All log output goes to stdout in JSON format.
//
// Why JSON output?
// - Easy to parse with log aggregation tools (ELK, Splunk, CloudWatch)
// - Structured data is queryable (find all errors from user X)
// - Consistent format across different log levels
//
// Why return a pointer?
// slog.Logger is a large struct. Returning a pointer avoids copying it
// every time we pass the logger around.
//
// Usage:
//
//	logger := utils.GetLogger()
//	logger.Info("Server started", slog.String("port", "5000"))
//	logger.Error("Failed to connect", slog.Any("error", err))
func GetLogger() *slog.Logger {
	// Create JSON handler that writes to stdout
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		// ReplaceAttr is called for every log attribute
		// We use it to add stack traces to errors
		ReplaceAttr: replaceAttr,
	})

	logger := slog.New(h)
	return logger
}

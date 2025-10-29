// Package main is the entry point for the SeekTune song recognition application.
//
// SeekTune is a Shazam-like audio fingerprinting system that can:
// 1. Download songs from Spotify and YouTube
// 2. Generate audio fingerprints using spectrograms and peak detection
// 3. Store fingerprints in a database (SQLite or MongoDB)
// 4. Match recorded audio against the database to identify songs
// 5. Serve a web interface via WebSocket for real-time song recognition
//
// Architecture Overview:
// This application follows a layered architecture:
//   - Command Layer (this file): Parses CLI commands and routes to handlers
//   - Handler Layer (cmdHandlers.go, socketHandlers.go): Implements business logic
//   - Service Layer (spotify, shazam, wav packages): Core functionality
//   - Data Layer (db package): Database abstraction for SQLite/MongoDB
//
// The application can run in two modes:
// 1. CLI mode: Execute one-off commands (find, download, save, erase)
// 2. Server mode: Run a WebSocket server for the React frontend
//
// Related files:
//   - cmdHandlers.go: Implementation of CLI command handlers
//   - socketHandlers.go: WebSocket event handlers for the frontend
package main

import (
	// Standard library imports
	"context"  // Used for passing request-scoped values and cancellation signals
	"flag"     // Command-line flag parsing for the 'serve' and 'save' subcommands
	"fmt"      // Formatted I/O (printing messages to console)
	"log/slog" // Structured logging (newer Go logging package with key-value pairs)
	"os"       // Operating system functionality (file operations, command-line args, exit codes)

	// Internal package imports
	// Note: In Go, we import packages by their module path (defined in go.mod)
	"song/utils" // Utility functions (logging, file operations, env vars)

	// External dependencies
	// These are third-party packages that provide additional functionality
	"github.com/joho/godotenv"     // Loads environment variables from .env file
	"github.com/mdobak/go-xerrors" // Enhanced error handling with stack traces
)

// main is the entry point of the application.
//
// Application Lifecycle:
// 1. Create necessary directories (tmp, songs)
// 2. Load environment variables from .env file
// 3. Parse command-line arguments to determine which subcommand to run
// 4. Route to the appropriate handler function
//
// The function uses a switch statement to implement a CLI with subcommands,
// similar to tools like git (git commit, git push, etc.) or docker (docker run, docker build).
//
// Error Handling Philosophy:
// Go doesn't have exceptions. Instead, functions return errors as values.
// We check errors explicitly with "if err != nil" and handle them appropriately.
// This makes error handling visible and forces us to think about what to do when things go wrong.
func main() {
	// Step 1: Create required directories
	// ====================================

	// Create a temporary directory for intermediate files (audio processing, downloads, etc.)
	// We create this at startup to ensure it exists before any operations need it
	err := utils.CreateFolder("tmp")
	if err != nil {
		// Error handling pattern: log the error but continue execution
		// We don't want the entire application to fail just because tmp dir creation failed
		logger := utils.GetLogger()

		// xerrors.New() wraps the error with stack trace information
		// This helps with debugging by showing exactly where the error occurred
		err := xerrors.New(err)

		// context.Background() creates an empty context
		// Contexts are used in Go to pass request-scoped values, cancellation signals, and deadlines
		// Here we use it for structured logging to potentially add request IDs or other metadata
		ctx := context.Background()

		// ErrorContext logs with structured fields (key-value pairs)
		// This is better than string concatenation because log aggregation tools can parse it
		logger.ErrorContext(ctx, "Failed create tmp dir.", slog.Any("error", err))
	}

	// Create the songs directory where downloaded audio files will be stored
	// SONGS_DIR is a constant defined in cmdHandlers.go
	err = utils.CreateFolder(SONGS_DIR)
	if err != nil {
		// Note: We're reusing the variable name 'err' here
		// In Go, we can shadow variables in inner scopes
		// The outer 'err' from CreateFolder("tmp") is no longer accessible here
		err := xerrors.New(err)
		logger := utils.GetLogger()
		ctx := context.Background()

		// fmt.Sprintf formats a string with placeholders (%v = value in default format)
		// This is similar to printf in C or format strings in Python
		logMsg := fmt.Sprintf("failed to create directory %v", SONGS_DIR)
		logger.ErrorContext(ctx, logMsg, slog.Any("error", err))
	}

	// Step 2: Validate command-line arguments
	// ========================================

	// os.Args is a slice (dynamic array) containing command-line arguments
	// os.Args[0] is the program name, os.Args[1] is the first argument (subcommand)
	// len() returns the length of a slice
	if len(os.Args) < 2 {
		// If no subcommand is provided, print usage and exit with error code 1
		// Exit code 0 = success, non-zero = error (Unix convention)
		fmt.Println("Expected 'find', 'download', 'erase', 'save', or 'serve' subcommands")
		os.Exit(1)
	}

	// Step 3: Load environment variables
	// ===================================

	// godotenv.Load() reads the .env file and loads variables into the environment
	// This allows us to keep sensitive data (API keys, database passwords) out of source code
	// The underscore (_) is the "blank identifier" - it discards the error return value
	// We use it here because we don't care if .env doesn't exist (env vars might be set another way)
	_ = godotenv.Load()

	// Step 4: Route to appropriate command handler
	// =============================================

	// Switch statement for command routing
	// This is a common pattern in Go for building CLI tools with subcommands
	// Each case handles a different subcommand and calls the appropriate handler function
	switch os.Args[1] {

	// FIND COMMAND: Identify a song from an audio file
	// Usage: go run *.go find path/to/audio.wav
	// This command takes an audio file, generates its fingerprint, and searches the database for matches
	case "find":
		// Validate that a file path was provided
		if len(os.Args) < 3 {
			fmt.Println("Usage: main.go find <path_to_wav_file>")
			os.Exit(1)
		}
		// os.Args[2] is the file path argument
		filePath := os.Args[2]

		// Call the find handler (defined in cmdHandlers.go)
		// This will:
		// 1. Read the WAV file
		// 2. Generate audio fingerprint
		// 3. Query database for matches
		// 4. Print results to console
		find(filePath)

	// DOWNLOAD COMMAND: Download songs from Spotify
	// Usage: go run *.go download https://open.spotify.com/track/...
	// This command downloads a song/album/playlist from Spotify, converts to WAV, and stores fingerprints
	case "download":
		if len(os.Args) < 3 {
			fmt.Println("Usage: main.go download <spotify_url>")
			os.Exit(1)
		}
		url := os.Args[2]

		// Call the download handler (defined in cmdHandlers.go)
		// This will:
		// 1. Parse the Spotify URL (track/album/playlist)
		// 2. Fetch metadata from Spotify API
		// 3. Search and download from YouTube
		// 4. Convert to WAV format
		// 5. Generate and store fingerprints in database
		download(url)

	// SERVE COMMAND: Start the WebSocket server for the web frontend
	// Usage: go run *.go serve [-proto http|https] [-p 5000]
	// This starts a server that the React frontend can connect to for real-time song recognition
	case "serve":
		// flag.NewFlagSet creates a new set of command-line flags for this subcommand
		// This allows us to have different flags for different subcommands
		// flag.ExitOnError means the program will exit if flag parsing fails
		serveCmd := flag.NewFlagSet("serve", flag.ExitOnError)

		// Define flags for the serve command
		// serveCmd.String() creates a string flag with a default value and description
		// It returns a *string (pointer to string) so we can modify it after parsing
		protocol := serveCmd.String("proto", "http", "Protocol to use (http or https)")
		port := serveCmd.String("p", "5000", "Port to use")

		// Parse the flags from command-line arguments
		// os.Args[2:] is a slice containing all arguments after "serve"
		// The colon syntax [2:] means "from index 2 to the end"
		serveCmd.Parse(os.Args[2:])

		// Dereference the pointers with * to get the actual string values
		// We use pointers here because flag.String() needs to modify the value during parsing
		serve(*protocol, *port)

	// ERASE COMMAND: Delete all songs and fingerprints from the database
	// Usage: go run *.go erase
	// This is a cleanup command that wipes the database and deletes downloaded song files
	case "erase":
		// Call the erase handler (defined in cmdHandlers.go)
		// This will:
		// 1. Delete all fingerprints from database
		// 2. Delete all songs from database
		// 3. Delete all WAV files from the songs directory
		erase(SONGS_DIR)

	// SAVE COMMAND: Add local audio files to the database
	// Usage: go run *.go save [-f] path/to/audio.mp3
	// This command processes local audio files (any format) and adds them to the database
	case "save":
		// Create a flag set for the save command
		indexCmd := flag.NewFlagSet("save", flag.ExitOnError)

		// Define the --force flag (optional)
		// Bool() creates a boolean flag that defaults to false
		force := indexCmd.Bool("force", false, "save song with or without YouTube ID")

		// BoolVar() is an alternative way to define a flag that stores the value in an existing variable
		// This creates a shorthand version of the same flag (-f instead of --force)
		// Both flags point to the same variable, so setting either one sets both
		indexCmd.BoolVar(force, "f", false, "save song with or without YouTube ID (shorthand)")

		// Parse flags from arguments after "save"
		indexCmd.Parse(os.Args[2:])

		// NArg() returns the number of non-flag arguments
		// After parsing flags, we need at least one argument (the file path)
		if indexCmd.NArg() < 1 {
			fmt.Println("Usage: main.go save [-f|--force] <path_to_wav_file_or_dir>")
			os.Exit(1)
		}

		// Arg(0) returns the first non-flag argument (the file path)
		filePath := indexCmd.Arg(0)

		// Call the save handler (defined in cmdHandlers.go)
		// The *force dereferences the pointer to get the boolean value
		// This will:
		// 1. Read metadata from the audio file
		// 2. Search for YouTube ID (unless --force is used)
		// 3. Convert to WAV format
		// 4. Generate and store fingerprints
		save(filePath, *force)

	// DEFAULT CASE: Invalid subcommand
	// This catches any subcommand that doesn't match the cases above
	default:
		fmt.Println("Expected 'find', 'download', 'erase', 'save', or 'serve' subcommands")
		os.Exit(1)
	}

	// Note: There's no explicit return statement here
	// In Go, main() implicitly returns when it reaches the end
	// The program exits with code 0 (success) unless we explicitly call os.Exit() with a different code
}

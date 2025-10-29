// Package main - Command Handlers
//
// This file contains the implementation of all CLI command handlers.
// These functions are called from main.go based on the subcommand provided.
//
// Command Handlers:
//   - find(): Identify a song from an audio file
//   - download(): Download songs from Spotify/YouTube
//   - serve(): Start the WebSocket server for the web frontend
//   - erase(): Delete all songs and fingerprints from the database
//   - save(): Add local audio files to the database
//
// Architecture Pattern:
// These handlers act as the "Controller" layer in an MVC-like architecture.
// They orchestrate calls to various services (spotify, shazam, wav, db packages)
// and handle user-facing output (console messages, error reporting).
//
// Related files:
//   - main.go: Routes commands to these handlers
//   - socketHandlers.go: WebSocket event handlers (similar but for web clients)
package main

import (
	// Standard library imports
	"context"       // Request-scoped values and cancellation
	"crypto/tls"    // TLS/SSL configuration for HTTPS
	"fmt"           // Formatted I/O
	"log"           // Simple logging (used by socket.io library)
	"log/slog"      // Structured logging
	"math"          // Mathematical functions (rounding, etc.)
	"net/http"      // HTTP server and client
	"os"            // Operating system functionality
	"path/filepath" // File path manipulation (cross-platform)
	"strconv"       // String conversions (string to int, float, etc.)
	"strings"       // String manipulation functions

	// Internal packages
	"song/db"      // Database abstraction layer
	"song/shazam"  // Audio fingerprinting and matching
	"song/spotify" // Spotify API integration
	"song/utils"   // Utility functions
	"song/wav"     // WAV file operations

	// External dependencies
	"github.com/fatih/color"                                         // Colored terminal output
	socketio "github.com/googollee/go-socket.io"                     // WebSocket library for real-time communication
	"github.com/googollee/go-socket.io/engineio"                     // Engine.IO (transport layer for Socket.IO)
	"github.com/googollee/go-socket.io/engineio/transport"           // Transport interface
	"github.com/googollee/go-socket.io/engineio/transport/polling"   // HTTP long-polling transport
	"github.com/googollee/go-socket.io/engineio/transport/websocket" // WebSocket transport
	"github.com/mdobak/go-xerrors"                                   // Enhanced error handling
)

// Constants
// In Go, constants are immutable values defined at compile time
const (
	// SONGS_DIR is the directory where downloaded song files are stored
	// This is used across multiple functions, so we define it as a package-level constant
	SONGS_DIR = "songs"
)

// Package-level variables
// These are accessible to all functions in this package
var (
	// yellow is a pre-configured color printer for error messages
	// We use yellow for warnings/errors to make them stand out in the terminal
	// color.New() creates a new color object with the specified foreground color
	yellow = color.New(color.FgYellow)
)

// find identifies a song from an audio file by matching its fingerprint against the database.
//
// This function implements the core song recognition workflow:
// 1. Read the WAV file and extract audio data
// 2. Convert raw bytes to float64 samples for processing
// 3. Generate audio fingerprint using the Shazam algorithm
// 4. Query the database for matching fingerprints
// 5. Display results sorted by match score
//
// Parameters:
//   - filePath: Path to the audio file (must be in WAV format)
//
// The function prints results directly to the console and doesn't return anything.
// This is appropriate for a CLI command where the user expects immediate feedback.
//
// Data Flow:
//
//	WAV file → Audio samples → Fingerprint → Database query → Match results
//
// Related functions:
//   - wav.ReadWavInfo(): Reads WAV file header and data
//   - shazam.FindMatches(): Core fingerprinting and matching logic
func find(filePath string) {
	// Step 1: Read the WAV file
	// ========================

	// ReadWavInfo parses the WAV file header and reads the audio data
	// It returns a struct containing sample rate, duration, channels, and raw audio bytes
	wavInfo, err := wav.ReadWavInfo(filePath)
	if err != nil {
		// Print error in yellow color and return early
		// Early return is a common Go pattern to avoid deeply nested if statements
		yellow.Println("Error reading wave info:", err)
		return
	}

	// Step 2: Convert bytes to samples
	// =================================

	// WAV files store audio as raw bytes, but we need float64 values for signal processing
	// This conversion handles different bit depths (8-bit, 16-bit, 24-bit, 32-bit)
	// and normalizes values to the range [-1.0, 1.0]
	samples, err := wav.WavBytesToSamples(wavInfo.Data)
	if err != nil {
		yellow.Println("Error converting to samples:", err)
		return
	}

	// Step 3: Find matches using the Shazam algorithm
	// ================================================

	// FindMatches performs the entire fingerprinting and matching pipeline:
	// 1. Generate spectrogram (time-frequency representation)
	// 2. Extract peaks (prominent frequency points)
	// 3. Create fingerprint (hash of peak pairs)
	// 4. Query database for matching fingerprints
	// 5. Score and rank matches
	//
	// It returns:
	// - matches: Slice of Match structs sorted by score (highest first)
	// - searchDuration: How long the search took (for performance monitoring)
	// - err: Any error that occurred during processing
	matches, searchDuration, err := shazam.FindMatches(samples, wavInfo.Duration, wavInfo.SampleRate)
	if err != nil {
		yellow.Println("Error finding matches:", err)
		return
	}

	// Step 4: Handle no matches case
	// ===============================

	// If no matches were found, inform the user and exit
	// len() returns the length of a slice (0 if empty)
	if len(matches) == 0 {
		fmt.Println("\nNo match found.")
		fmt.Printf("\nSearch took: %s\n", searchDuration)
		return
	}

	// Step 5: Display results
	// =======================

	// Limit display to top 20 matches to avoid overwhelming output
	// This is a common UX pattern - show the most relevant results first
	msg := "Matches:"
	topMatches := matches
	if len(matches) >= 20 {
		msg = "Top 20 matches:"
		// Slice syntax [start:end] - here [:20] means "from beginning to index 20"
		// This creates a new slice that references the same underlying array (no copying)
		topMatches = matches[:20]
	}

	// Print all matches with formatting
	fmt.Println(msg)

	// Range loop iterates over a slice
	// The underscore (_) discards the index because we don't need it
	// This is the "blank identifier" - it tells Go we're intentionally ignoring a value
	for _, match := range topMatches {
		// Printf formats and prints with placeholders:
		// %s = string, %.2f = float with 2 decimal places
		// \t = tab character for indentation
		fmt.Printf("\t- %s by %s, score: %.2f\n",
			match.SongTitle, match.SongArtist, match.Score)
	}

	// Display search performance and final prediction
	fmt.Printf("\nSearch took: %s\n", searchDuration)

	// The first match (index 0) has the highest score
	// We access it directly because we already checked that matches is not empty
	topMatch := topMatches[0]
	fmt.Printf("\nFinal prediction: %s by %s , score: %.2f\n",
		topMatch.SongTitle, topMatch.SongArtist, topMatch.Score)
}

// download fetches songs from Spotify and adds them to the database.
//
// This function handles three types of Spotify URLs:
// 1. Track: https://open.spotify.com/track/...
// 2. Album: https://open.spotify.com/album/...
// 3. Playlist: https://open.spotify.com/playlist/...
//
// For each song, the function:
// 1. Fetches metadata from Spotify API (title, artist, duration)
// 2. Searches for the song on YouTube
// 3. Downloads the audio from YouTube
// 4. Converts to WAV format
// 5. Generates audio fingerprint
// 6. Stores fingerprint in database
//
// Parameters:
//   - spotifyURL: The Spotify URL to download (track/album/playlist)
//
// URL Pattern Matching:
// We use simple string matching to determine the URL type.
// This is less robust than regex but sufficient for well-formed Spotify URLs.
//
// Error Handling:
// Errors are logged but don't stop execution. This allows partial success
// (e.g., downloading 9 out of 10 songs in an album even if one fails).
//
// Related functions:
//   - spotify.DlSingleTrack(): Downloads a single track
//   - spotify.DlAlbum(): Downloads all tracks in an album
//   - spotify.DlPlaylist(): Downloads all tracks in a playlist
func download(spotifyURL string) {
	// Ensure the songs directory exists before downloading
	// This is defensive programming - we create it in main() too, but check again here
	err := utils.CreateFolder(SONGS_DIR)
	if err != nil {
		// Wrap error with stack trace for debugging
		err := xerrors.New(err)
		logger := utils.GetLogger()
		ctx := context.Background()
		logMsg := fmt.Sprintf("failed to create directory %v", SONGS_DIR)
		logger.ErrorContext(ctx, logMsg, slog.Any("error", err))
	}

	// Check URL type and route to appropriate download function
	// Note: These are not mutually exclusive checks (all three could theoretically match)
	// but in practice, Spotify URLs only contain one of these keywords

	// Handle album downloads
	// strings.Contains checks if the first string contains the second as a substring
	if strings.Contains(spotifyURL, "album") {
		// The underscore (_) discards the return value (number of tracks downloaded)
		// We use it here because we're not doing anything with that information in CLI mode
		_, err := spotify.DlAlbum(spotifyURL, SONGS_DIR)
		if err != nil {
			yellow.Println("Error: ", err)
		}
	}

	// Handle playlist downloads
	if strings.Contains(spotifyURL, "playlist") {
		_, err := spotify.DlPlaylist(spotifyURL, SONGS_DIR)
		if err != nil {
			yellow.Println("Error: ", err)
		}
	}

	// Handle single track downloads
	if strings.Contains(spotifyURL, "track") {
		_, err := spotify.DlSingleTrack(spotifyURL, SONGS_DIR)
		if err != nil {
			yellow.Println("Error: ", err)
		}
	}

	// Note: If the URL doesn't match any of these patterns, nothing happens
	// This is a silent failure - we could improve this by adding an else clause
	// to warn the user about invalid URLs
}

// serve starts the WebSocket server for the React frontend.
//
// This function sets up a Socket.IO server that handles real-time communication
// between the web frontend and the Go backend. Socket.IO provides:
// - Automatic reconnection
// - Fallback to HTTP long-polling if WebSocket is unavailable
// - Event-based communication (like a message bus)
//
// The server supports two transport mechanisms:
// 1. WebSocket: Full-duplex communication over a single TCP connection
// 2. HTTP Long-Polling: Fallback for environments that block WebSockets
//
// Parameters:
//   - protocol: "http" or "https" (determines if TLS is used)
//   - port: Port number to listen on (e.g., "5000")
//
// WebSocket vs HTTP:
// - HTTP: Request-response model, client initiates all communication
// - WebSocket: Bidirectional, server can push data to client anytime
// - Use WebSocket for real-time features (live updates, chat, notifications)
//
// Concurrency Note:
// The Socket.IO server runs in a separate goroutine, allowing the HTTP server
// to run concurrently. This is Go's approach to concurrent programming.
//
// Related functions:
//   - serveHTTP(): Starts the HTTP/HTTPS server
//   - handleTotalSongs(), handleSongDownload(), etc.: Event handlers in socketHandlers.go

func serve(protocol, port string) { // Normalize protocol to lowercase for consistent comparison
	// This allows users to type "HTTP", "Http", or "http" - all work the same
	protocol = strings.ToLower(protocol)

	// CORS (Cross-Origin Resource Sharing) configuration
	// This function determines if a request from a different origin is allowed
	// Returning true means we allow all origins (permissive for development)
	// In production, you'd check the origin against a whitelist
	var allowOriginFunc = func(r *http.Request) bool {
		return true
	}

	// Create a new Socket.IO server with configuration options
	// The & operator takes the address of the struct (creates a pointer)
	// We use a pointer here because the Options struct is large and we want to avoid copying
	server := socketio.NewServer(&engineio.Options{
		// Transports define how clients can connect
		// We support both WebSocket and HTTP long-polling
		Transports: []transport.Transport{
			// Polling transport (HTTP long-polling)
			// The & creates a pointer to the struct
			// We use pointers here because the Transport interface requires pointer receivers
			&polling.Transport{
				CheckOrigin: allowOriginFunc,
			},
			// WebSocket transport (preferred, faster)
			&websocket.Transport{
				CheckOrigin: allowOriginFunc,
			},
		},
	})

	// Register event handlers
	// Socket.IO uses an event-driven model similar to Node.js EventEmitter

	// OnConnect fires when a client establishes a connection
	// The "/" is the namespace (Socket.IO supports multiple namespaces on one server)
	// The function is a closure that captures the socket connection
	server.OnConnect("/", func(socket socketio.Conn) error {
		// SetContext stores arbitrary data with the connection
		// Here we set an empty string, but you could store user ID, session data, etc.
		socket.SetContext("")

		// Log the connection with the unique socket ID
		// Each connection gets a unique ID for tracking
		log.Println("CONNECTED: ", socket.ID())

		// Returning nil means the connection is accepted
		// Returning an error would reject the connection
		return nil
	})

	// Register custom event handlers
	// These handle specific events emitted by the client
	// The handler functions are defined in socketHandlers.go

	// "totalSongs" event: Client requests the number of songs in database
	server.OnEvent("/", "totalSongs", handleTotalSongs)

	// "newDownload" event: Client wants to download a song from Spotify
	server.OnEvent("/", "newDownload", handleSongDownload)

	// "newRecording" event: Client sends recorded audio to save
	server.OnEvent("/", "newRecording", handleNewRecording)

	// "newFingerprint" event: Client sends audio fingerprint to match
	server.OnEvent("/", "newFingerprint", handleNewFingerprint)

	// OnError fires when an error occurs on a connection
	// This is a catch-all error handler for debugging
	server.OnError("/", func(s socketio.Conn, e error) {
		log.Println("meet error:", e)
	})

	// OnDisconnect fires when a client disconnects
	// The reason parameter explains why (client closed, timeout, error, etc.)
	server.OnDisconnect("/", func(s socketio.Conn, reason string) {
		log.Println("closed", reason)
	})

	// Start the Socket.IO server in a goroutine
	// Goroutines are lightweight threads managed by the Go runtime
	// The "go" keyword launches a function in a new goroutine
	go func() {
		// This is an anonymous function (lambda/closure)
		// It runs concurrently with the main goroutine
		if err := server.Serve(); err != nil {
			// log.Fatalf prints the error and exits the program with code 1
			// This is appropriate here because if Socket.IO fails, the app can't function
			log.Fatalf("socketio listen error: %s\n", err)
		}
	}()

	// defer schedules a function to run when the surrounding function returns
	// This ensures cleanup happens even if we return early or panic
	// Deferred functions run in LIFO order (last defer runs first)
	defer server.Close()

	// Determine if we should use HTTPS based on the protocol parameter
	serveHTTPS := protocol == "https"

	// Start the HTTP/HTTPS server (this blocks until the server stops)
	serveHTTP(server, serveHTTPS, port)
}

// serveHTTP starts the HTTP or HTTPS server with the Socket.IO handler.
//
// This function configures and starts the web server that serves:
// 1. Socket.IO endpoints (/socket.io/*)
// 2. Static files (HTML, CSS, JS) from the "static" directory
//
// HTTP vs HTTPS:
// - HTTP: Unencrypted communication (fine for local development)
// - HTTPS: Encrypted with TLS/SSL (required for production, especially with WebSockets)
//
// Parameters:
//   - socketServer: The Socket.IO server instance (pointer because it's large and mutable)
//   - serveHTTPS: Whether to use HTTPS (true) or HTTP (false)
//   - port: Port number as a string (e.g., "5000")
//
// Why pointers?
// socketServer is a pointer (*socketio.Server) because:
// 1. The Server struct is large - copying it would be expensive
// 2. We need to modify its state (handling connections)
// 3. Multiple goroutines need to access the same server instance
//
// Blocking Behavior:
// This function blocks (doesn't return) until the server stops.
// That's why we call it last in serve() - nothing after it will execute.
func serveHTTP(socketServer *socketio.Server, serveHTTPS bool, port string) {
	// Register HTTP handlers
	// http.Handle registers a handler for a specific path pattern

	// Socket.IO endpoint
	// All Socket.IO traffic goes through /socket.io/*
	// The socketServer implements the http.Handler interface
	http.Handle("/socket.io/", socketServer)

	// Static file server for the React frontend
	// http.FileServer creates a handler that serves files from a directory
	// http.Dir("static") specifies the directory to serve from
	// This serves index.html, app.js, styles.css, etc.
	http.Handle("/", http.FileServer(http.Dir("static")))

	// HTTPS configuration
	if serveHTTPS {
		// Construct the address string
		// Format: ":port" means "listen on all network interfaces on this port"
		// Example: ":5000" listens on 0.0.0.0:5000
		httpsAddr := ":" + port

		// Create an HTTP server with TLS configuration
		// We use & to create a pointer to the Server struct
		httpsServer := &http.Server{
			Addr: httpsAddr,

			// TLS (Transport Layer Security) configuration
			// This configures the encryption settings for HTTPS
			TLSConfig: &tls.Config{
				// MinVersion specifies the minimum TLS version to accept
				// TLS 1.2 is the minimum secure version (TLS 1.0 and 1.1 have vulnerabilities)
				MinVersion: tls.VersionTLS12,
			},

			// Handler is what processes HTTP requests
			// We use the socketServer which handles both Socket.IO and static files
			Handler: socketServer,
		}

		// Load TLS certificates
		// HTTPS requires a certificate (proves server identity) and private key (for encryption)

		// Default paths for Let's Encrypt certificates
		// Let's Encrypt is a free certificate authority
		cert_key_default := "/etc/letsencrypt/live/localport.online/privkey.pem"
		cert_file_default := "/etc/letsencrypt/live/localport.online/fullchain.pem"

		// Get certificate paths from environment variables (with defaults)
		// This allows different deployments to use different certificates
		cert_key := utils.GetEnv("CERT_KEY", cert_key_default)
		cert_file := utils.GetEnv("CERT_FILE", cert_file_default)

		// Validate that certificates are configured
		if cert_key == "" || cert_file == "" {
			// log.Fatal prints the message and exits with code 1
			// This is appropriate because we can't run HTTPS without certificates
			log.Fatal("Missing cert")
		}

		log.Printf("Starting HTTPS server on %s\n", httpsAddr)

		// ListenAndServeTLS starts the HTTPS server
		// It loads the certificate and key, then starts accepting connections
		// This function blocks until the server stops or encounters an error
		if err := httpsServer.ListenAndServeTLS(cert_file, cert_key); err != nil {
			log.Fatalf("HTTPS server ListenAndServeTLS: %v", err)
		}
	}

	// HTTP configuration (no encryption)
	// This code only runs if serveHTTPS is false
	log.Printf("Starting HTTP server on port %v", port)

	// ListenAndServe starts the HTTP server
	// The first parameter is the address (":port" means all interfaces)
	// The second parameter is the handler (nil means use the default mux we configured with http.Handle)
	// This function blocks until the server stops or encounters an error
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("HTTP server ListenAndServe: %v", err)
	}

	// Note: Only one of the ListenAndServe calls will execute
	// If HTTPS is enabled, the HTTP code never runs
	// Both calls block, so the function never returns during normal operation
}

// erase deletes all songs and fingerprints from the database and filesystem.
//
// This is a destructive operation that:
// 1. Deletes all fingerprints from the database
// 2. Deletes all song metadata from the database
// 3. Deletes all audio files (.wav, .m4a) from the songs directory
//
// Use cases:
// - Starting fresh with a new song library
// - Clearing test data during development
// - Freeing up disk space
//
// Parameters:
//   - songsDir: Directory containing song files to delete
//
// Error Handling:
// Errors are logged but don't stop execution. This allows partial cleanup
// (e.g., deleting database even if file deletion fails).
//
// Database Abstraction:
// This function works with both SQLite and MongoDB because it uses the
// DBClient interface. The actual implementation is selected at runtime.
//
// Related functions:
//   - db.NewDBClient(): Factory function that returns the configured database
//   - filepath.Walk(): Recursively traverses a directory tree
func erase(songsDir string) {
	// Set up logging context
	logger := utils.GetLogger()
	ctx := context.Background()

	// Step 1: Delete database records
	// ================================

	// Create a database client using the factory pattern
	// NewDBClient() returns either a SQLite or MongoDB client based on env vars
	// This is polymorphism - we don't care which implementation we get
	dbClient, err := db.NewDBClient()
	if err != nil {
		msg := fmt.Sprintf("Error creating DB client: %v\n", err)
		logger.ErrorContext(ctx, msg, slog.Any("error", err))
	}

	// Delete all fingerprints
	// In SQLite, this is "DELETE FROM fingerprints"
	// In MongoDB, this is db.collection("fingerprints").deleteMany({})
	err = dbClient.DeleteCollection("fingerprints")
	if err != nil {
		msg := fmt.Sprintf("Error deleting collection: %v\n", err)
		logger.ErrorContext(ctx, msg, slog.Any("error", err))
	}

	// Delete all songs
	// This removes the song metadata (title, artist, YouTube ID)
	err = dbClient.DeleteCollection("songs")
	if err != nil {
		msg := fmt.Sprintf("Error deleting collection: %v\n", err)
		logger.ErrorContext(ctx, msg, slog.Any("error", err))
	}

	// Step 2: Delete audio files from filesystem
	// ===========================================

	// filepath.Walk recursively traverses a directory tree
	// It calls the provided function for each file and directory
	// This is similar to os.walk() in Python or fs.walk() in Node.js
	err = filepath.Walk(songsDir, func(path string, info os.FileInfo, err error) error {
		// The function receives:
		// - path: Full path to the current file/directory
		// - info: File metadata (size, permissions, is directory, etc.)
		// - err: Any error that occurred accessing this path

		// If there was an error accessing this path, propagate it
		if err != nil {
			return err
		}

		// Only process files, not directories
		// IsDir() returns true for directories, false for files
		// The ! operator negates the boolean (not a directory = is a file)
		if !info.IsDir() {
			// Get the file extension
			// filepath.Ext returns the extension including the dot (e.g., ".wav")
			ext := filepath.Ext(path)

			// Only delete audio files
			// We check for .wav (our processed format) and .m4a (downloaded format)
			// The || operator is logical OR (true if either condition is true)
			if ext == ".wav" || ext == ".m4a" {
				// os.Remove deletes the file
				// This is the equivalent of rm in Unix or del in Windows
				err := os.Remove(path)
				if err != nil {
					// Return the error to stop walking
					// This prevents us from trying to delete more files if we don't have permission
					return err
				}
			}
		}

		// Return nil to continue walking
		// If we return an error, Walk stops immediately
		return nil
	})

	// Check if Walk encountered any errors
	if err != nil {
		msg := fmt.Sprintf("Error walking through directory %s: %v\n", songsDir, err)
		logger.ErrorContext(ctx, msg, slog.Any("error", err))
	}

	// Confirm completion to the user
	fmt.Println("Erase complete")
}

// save adds local audio files to the database.
//
// This function processes local audio files (any format supported by ffmpeg)
// and adds them to the song recognition database. It can handle:
// - Single audio files
// - Directories containing multiple audio files
//
// For each file, the function:
// 1. Extracts metadata (title, artist, album) using ffprobe
// 2. Searches for a YouTube ID (optional with --force flag)
// 3. Converts to WAV format
// 4. Generates audio fingerprint
// 5. Stores fingerprint in database
//
// Parameters:
//   - path: Path to an audio file or directory
//   - force: If true, save songs even without a YouTube ID
//
// The --force flag:
// YouTube IDs are used by the frontend to display videos. Without a YouTube ID,
// the song can still be recognized but won't show a video. The --force flag
// allows saving songs even if we can't find them on YouTube.
//
// Error Handling:
// Errors for individual files are logged but don't stop processing.
// This allows batch processing where some files might fail.
//
// Related functions:
//   - saveSong(): Processes a single audio file
//   - filepath.Walk(): Recursively processes directories
func save(path string, force bool) {
	// Get information about the path (file or directory?)
	// os.Stat returns file metadata without reading the file contents
	// This is like stat() in Unix or fs.stat() in Node.js
	fileInfo, err := os.Stat(path)
	if err != nil {
		// Common errors: file doesn't exist, no permission, etc.
		fmt.Printf("Error stating path %v: %v\n", path, err)
		return
	}

	// Check if the path is a directory or a file
	// IsDir() returns true for directories, false for files
	if fileInfo.IsDir() {
		// Process all files in the directory recursively
		// filepath.Walk traverses the directory tree
		err := filepath.Walk(path, func(filePath string, info os.FileInfo, err error) error {
			// This function is called for each file and directory

			if err != nil {
				// Error accessing this path - log and continue
				fmt.Printf("Error walking the path %v: %v\n", filePath, err)
				return err
			}

			// Process only files, skip directories
			// We check !IsDir() because we want files, not directories
			if !info.IsDir() {
				// Process this audio file
				err := saveSong(filePath, force)
				if err != nil {
					// Log the error but continue processing other files
					// This is graceful degradation - one bad file doesn't stop the batch
					fmt.Printf("Error saving song (%v): %v\n", filePath, err)
				}
			}

			// Return nil to continue walking
			// Returning an error would stop the walk immediately
			return nil
		})

		if err != nil {
			fmt.Printf("Error walking the directory %v: %v\n", path, err)
		}
	} else {
		// Path is a single file - process it directly
		err := saveSong(path, force)
		if err != nil {
			fmt.Printf("Error saving song (%v): %v\n", path, err)
		}
	}
}

// saveSong processes a single audio file and adds it to the database.
//
// This is a helper function called by save() for each audio file.
// It handles the complete workflow of adding a local file to the database.
//
// Processing Pipeline:
// 1. Extract metadata (title, artist, album, duration) using ffprobe
// 2. Search for YouTube ID (for frontend video display)
// 3. Convert audio to WAV format
// 4. Generate audio fingerprint
// 5. Store fingerprint in database
// 6. Move WAV file to songs directory
//
// Parameters:
//   - filePath: Path to the audio file (any format supported by ffmpeg)
//   - force: If true, save even without a YouTube ID
//
// Returns:
//   - error: Any error that occurred during processing (nil on success)
//
// Why return error instead of logging?
// This function is called in a loop by save(). Returning errors allows
// the caller to decide how to handle them (log, retry, stop, etc.).
//
// Pointer Usage:
// We use &spotify.Track{} to create a pointer to a Track struct.
// This is necessary because ProcessAndSaveSong expects a pointer.
// Later we dereference it with *track when calling GetYoutubeId.
//
// Related functions:
//   - wav.GetMetadata(): Extracts metadata using ffprobe
//   - spotify.GetYoutubeId(): Searches YouTube for the song
//   - spotify.ProcessAndSaveSong(): Converts, fingerprints, and stores
func saveSong(filePath string, force bool) error {
	// Step 1: Extract metadata from the audio file
	// =============================================

	// GetMetadata uses ffprobe (part of ffmpeg) to read audio file metadata
	// This works with any format ffmpeg supports (MP3, FLAC, M4A, OGG, etc.)
	metadata, err := wav.GetMetadata(filePath)
	if err != nil {
		// Return error to caller - they'll decide how to handle it
		return err
	}

	// Step 2: Parse duration from string to float
	// ============================================

	// ffprobe returns duration as a string (e.g., "245.5")
	// We need to convert it to a float64 for calculations
	// strconv.ParseFloat converts string to float64
	// The second parameter (64) specifies 64-bit precision
	durationFloat, err := strconv.ParseFloat(metadata.Format.Duration, 64)
	if err != nil {
		// fmt.Errorf creates a new error with a formatted message
		// %v is a placeholder for any value in its default format
		return fmt.Errorf("failed to parse duration to float: %v", err)
	}

	// Step 3: Build a Track struct from metadata
	// ===========================================

	// Extract tags (metadata fields) from the audio file
	// Common tags: title, artist, album, genre, year, etc.
	tags := metadata.Format.Tags

	// Create a Track struct with the metadata
	// We use & to create a pointer to the struct
	// Why a pointer? ProcessAndSaveSong needs to modify the track, and
	// passing a pointer avoids copying the entire struct
	track := &spotify.Track{
		Album:  tags["album"],
		Artist: tags["artist"],
		Title:  tags["title"],
		// math.Round rounds to nearest integer, int() converts float to int
		// We round because duration in seconds doesn't need decimal precision
		Duration: int(math.Round(durationFloat)),
	}

	// Step 4: Search for YouTube ID
	// ==============================

	// GetYoutubeId searches YouTube for a video matching this song
	// The YouTube ID is used by the frontend to display the music video
	// We dereference the pointer with * to pass the Track value (not pointer)
	ytID, err := spotify.GetYoutubeId(*track)

	// Only fail if YouTube search fails AND force flag is not set
	// The && operator is logical AND (both conditions must be true)
	// The ! operator negates the boolean (not force = force is false)
	if err != nil && !force {
		// Without --force, we require a YouTube ID
		// This ensures the frontend can display videos for all songs
		return fmt.Errorf("failed to get YouTube ID for song: %v", err)
	}

	// Step 5: Handle missing metadata
	// ================================

	// Extract filename without extension as a fallback for title
	// filepath.Base gets the filename from the full path
	// strings.TrimSuffix removes the extension
	// Example: "/path/to/song.mp3" → "song"
	fileName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))

	// If metadata doesn't include a title, use the filename
	// This is common with files that don't have proper ID3 tags
	if track.Title == "" {
		track.Title = fileName
	}

	// Artist is required - we can't identify a song without knowing the artist
	// This is a business rule: every song must have an artist
	if track.Artist == "" {
		return fmt.Errorf("no artist found in metadata")
	}

	// Step 6: Process and save the song
	// ==================================

	// ProcessAndSaveSong does the heavy lifting:
	// 1. Converts audio to WAV format
	// 2. Generates audio fingerprint using Shazam algorithm
	// 3. Stores fingerprint in database
	// 4. Registers song metadata in database
	err = spotify.ProcessAndSaveSong(filePath, track.Title, track.Artist, ytID)
	if err != nil {
		return fmt.Errorf("failed to process or save song: %v", err)
	}

	// Step 7: Move WAV file to songs directory
	// =========================================

	// After processing, the WAV file is in the same directory as the original
	// We need to move it to the songs directory for organization

	// Construct the WAV filename (same name, different extension)
	wavFile := fileName + ".wav"

	// filepath.Join constructs a path from components
	// It handles OS-specific path separators (/ on Unix, \ on Windows)
	// filepath.Dir gets the directory part of a path
	sourcePath := filepath.Join(filepath.Dir(filePath), wavFile)
	newFilePath := filepath.Join(SONGS_DIR, wavFile)

	// Move the file to the songs directory
	// MoveFile is a utility function that handles cross-filesystem moves
	err = utils.MoveFile(sourcePath, newFilePath)
	if err != nil {
		return fmt.Errorf("failed to rename temporary file to output file: %v", err)
	}

	// Success! Return nil to indicate no error
	// In Go, nil is the zero value for pointers, interfaces, and error types
	return nil
}

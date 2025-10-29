
// Package main - WebSocket Event Handlers
//
// This file handles real-time communication with the React frontend via Socket.IO.
// Unlike cmdHandlers.go (which handles CLI commands), these functions respond to
// events from web clients connected via WebSocket.
//
// Key Difference from HTTP:
// - HTTP: Client requests → Server responds (one-way, request-response)
// - WebSocket: Bidirectional channel, server can push updates to client anytime
//
// Event Handlers:
//   - handleTotalSongs: Returns count of songs in database
//   - handleSongDownload: Downloads songs from Spotify (with progress updates)
//   - handleNewRecording: Saves audio recorded in the browser
//   - handleNewFingerprint: Matches a fingerprint against the database
//
// Why WebSocket for this app?
// - Download progress updates (can't do this with regular HTTP)
// - Real-time song recognition results
// - Multiple clients can connect simultaneously
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"song/db"
	"song/models"
	"song/shazam"
	"song/spotify"
	"song/utils"
	"song/wav"
	"strings"
	"time"

	socketio "github.com/googollee/go-socket.io"
	"github.com/mdobak/go-xerrors"
)

// downloadStatus creates a JSON status message for the frontend.
//
// Why this helper exists:
// The frontend expects status updates in a specific format: {"type": "error|info|success", "message": "..."}
// This function standardizes the format so all handlers send consistent messages.
//
// Returns JSON string (not a struct) because Socket.IO expects string data.
func downloadStatus(statusType, message string) string {
	// map[string]interface{} is Go's way of creating a dynamic object (like {} in JavaScript)
	// interface{} means "any type" - allows mixing strings, numbers, booleans, etc.
	data := map[string]interface{}{"type": statusType, "message": message}

	jsonData, err := json.Marshal(data)
	if err != nil {
		logger := utils.GetLogger()
		ctx := context.Background()
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "failed to marshal data.", slog.Any("error", err))
		return ""
	}
	return string(jsonData)
}

// handleTotalSongs returns the number of songs in the database.
//
// This is called when the frontend loads to display the library size.
// Simple query handler - no complex logic.
//
// Socket.IO pattern:
// Client emits "totalSongs" event → This handler runs → We emit back "totalSongs" with the count
func handleTotalSongs(socket socketio.Conn) {
	logger := utils.GetLogger()
	ctx := context.Background()

	// Create database client (works with both SQLite and MongoDB)
	db, err := db.NewDBClient()
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "error connecting to DB", slog.Any("error", err))
		return
	}
	// defer ensures Close() runs when function exits (cleanup pattern)
	defer db.Close()

	totalSongs, err := db.TotalSongs()
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Log error getting total songs", slog.Any("error", err))
		return
	}

	// socket.Emit sends data back to the client
	// First param: event name, Second param: data to send
	socket.Emit("totalSongs", totalSongs)
}

// handleSongDownload processes Spotify URLs and downloads songs.
//
// This is the WebSocket version of the download() CLI command.
// Key difference: We send progress updates to the client via socket.Emit()
// so the frontend can show a progress bar or status messages.
//
// Workflow:
// 1. Parse URL type (track/album/playlist)
// 2. Fetch metadata from Spotify API
// 3. Send "info" status (e.g., "10 songs found")
// 4. Download each song (YouTube → WAV → Fingerprint → Database)
// 5. Send "success" or "error" status
//
// Why multiple Emit calls?
// Each Emit sends an update to the frontend immediately. This creates
// a real-time progress indicator for long-running downloads.
func handleSongDownload(socket socketio.Conn, spotifyURL string) {
	logger := utils.GetLogger()
	ctx := context.Background()

	// Album download
	if strings.Contains(spotifyURL, "album") {
		tracksInAlbum, err := spotify.AlbumInfo(spotifyURL)
		if err != nil {
			fmt.Println("log error: ", err)
			if len(err.Error()) <= 25 {
				socket.Emit("downloadStatus", downloadStatus("error", err.Error()))
				logger.Info(err.Error())
			} else {
				err := xerrors.New(err)
				logger.ErrorContext(ctx, "error getting album info", slog.Any("error", err))
			}
			return
		}

		// Send progress update: how many songs we found
		statusMsg := fmt.Sprintf("%v songs found in album.", len(tracksInAlbum))
		socket.Emit("downloadStatus", downloadStatus("info", statusMsg))

		totalTracksDownloaded, err := spotify.DlAlbum(spotifyURL, SONGS_DIR)
		if err != nil {
			socket.Emit("downloadStatus", downloadStatus("error", "Couldn't to download album."))
			err := xerrors.New(err)
			logger.ErrorContext(ctx, "failed to download album.", slog.Any("error", err))
			return
		}

		// Send success update with final count
		statusMsg = fmt.Sprintf("%d songs downloaded from album", totalTracksDownloaded)
		socket.Emit("downloadStatus", downloadStatus("success", statusMsg))
	}

	// Playlist download
	if strings.Contains(spotifyURL, "playlist") {
		tracksInPL, err := spotify.PlaylistInfo(spotifyURL)
		if err != nil {
			if len(err.Error()) <= 25 {
				socket.Emit("downloadStatus", downloadStatus("error", err.Error()))
				logger.Info(err.Error())
			} else {
				err := xerrors.New(err)
				logger.ErrorContext(ctx, "error getting album info", slog.Any("error", err))
			}
			return
		}

		statusMsg := fmt.Sprintf("%v songs found in playlist.", len(tracksInPL))
		socket.Emit("downloadStatus", downloadStatus("info", statusMsg))

		totalTracksDownloaded, err := spotify.DlPlaylist(spotifyURL, SONGS_DIR)
		if err != nil {
			socket.Emit("downloadStatus", downloadStatus("error", "Couldn't download playlist."))
			err := xerrors.New(err)
			logger.ErrorContext(ctx, "failed to download playlist.", slog.Any("error", err))
			return
		}

		statusMsg = fmt.Sprintf("%d songs downloaded from playlist.", totalTracksDownloaded)
		socket.Emit("downloadStatus", downloadStatus("success", statusMsg))
	}

	// Single track download
	if strings.Contains(spotifyURL, "track") {
		trackInfo, err := spotify.TrackInfo(spotifyURL)
		if err != nil {
			if len(err.Error()) <= 25 {
				socket.Emit("downloadStatus", downloadStatus("error", err.Error()))
				logger.Info(err.Error())
			} else {
				err := xerrors.New(err)
				logger.ErrorContext(ctx, "error getting album info", slog.Any("error", err))
			}
			return
		}

		// Check for duplicates before downloading
		// Why? Saves time and disk space if song already exists
		db, err := db.NewDBClient()
		if err != nil {
			fmt.Errorf("Log - error connecting to DB: %d", err)
		}
		defer db.Close()

		// GenerateSongKey creates a composite key: "title---artist"
		// This is used to check uniqueness (same song shouldn't be downloaded twice)
		song, songExists, err := db.GetSongByKey(utils.GenerateSongKey(trackInfo.Title, trackInfo.Artist))
		if err == nil {
			if songExists {
				statusMsg := fmt.Sprintf(
					"'%s' by '%s' already exists in the database (https://www.youtube.com/watch?v=%s)",
					song.Title, song.Artist, song.YoutubeID)
				socket.Emit("downloadStatus", downloadStatus("error", statusMsg))
				return
			}
		} else {
			err := xerrors.New(err)
			logger.ErrorContext(ctx, "failed to get song by key.", slog.Any("error", err))
		}

		totalDownloads, err := spotify.DlSingleTrack(spotifyURL, SONGS_DIR)
		if err != nil {
			if len(err.Error()) <= 25 {
				socket.Emit("downloadStatus", downloadStatus("error", err.Error()))
				logger.Info(err.Error())
			} else {
				err := xerrors.New(err)
				logger.ErrorContext(ctx, "error getting album info", slog.Any("error", err))
			}
			return
		}

		statusMsg := ""
		if totalDownloads != 1 {
			statusMsg = fmt.Sprintf("'%s' by '%s' failed to download", trackInfo.Title, trackInfo.Artist)
			socket.Emit("downloadStatus", downloadStatus("error", statusMsg))
		} else {
			statusMsg = fmt.Sprintf("'%s' by '%s' was downloaded", trackInfo.Title, trackInfo.Artist)
			socket.Emit("downloadStatus", downloadStatus("success", statusMsg))
		}
	}
}

// handleNewRecording saves audio recorded in the browser to a WAV file.
//
// Use case: User records audio through their microphone in the browser.
// The browser sends the audio data to the server for storage/analysis.
//
// Why base64?
// Binary audio data can't be sent directly over WebSocket as JSON.
// Base64 encoding converts binary to text (safe for JSON transmission).
//
// Data flow:
// Browser microphone → JavaScript AudioContext → Base64 encode → WebSocket → This handler → WAV file
func handleNewRecording(socket socketio.Conn, recordData string) {
	logger := utils.GetLogger()
	ctx := context.Background()

	// Parse JSON string into RecordData struct
	// RecordData contains: audio (base64), duration, channels, sampleRate, sampleSize
	var recData models.RecordData
	if err := json.Unmarshal([]byte(recordData), &recData); err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Failed to unmarshal record data.", slog.Any("error", err))
		return
	}

	err := utils.CreateFolder("recordings")
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Failed create folder.", slog.Any("error", err))
	}

	// Generate unique filename using timestamp
	// Format: SS_MM_HH_DD_MM_YYYY.wav (reversed for sorting)
	now := time.Now()
	fileName := fmt.Sprintf("%04d_%02d_%02d_%02d_%02d_%02d.wav",
		now.Second(), now.Minute(), now.Hour(),
		now.Day(), now.Month(), now.Year(),
	)
	filePath := "recordings/" + fileName

	// Decode base64 audio data back to binary
	// This reverses the encoding done in the browser
	decodedAudioData, err := base64.StdEncoding.DecodeString(recData.Audio)
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Failed to decode base64", slog.Any("error", err))
	}

	// Write WAV file with proper header
	// WriteWavFile creates a valid WAV file with correct format chunks
	err = wav.WriteWavFile(filePath, decodedAudioData, recData.SampleRate, recData.Channels, recData.SampleSize)
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Failed write wav file.", slog.Any("error", err))
	}
}

// handleNewFingerprint matches a fingerprint against the database.
//
// This is the core song recognition handler. The browser can generate
// fingerprints using WebAssembly (WASM) and send them here for matching.
//
// Why fingerprint in browser?
// - Reduces server load (fingerprinting is CPU-intensive)
// - Faster response (no need to upload full audio file)
// - Privacy (audio never leaves user's device)
//
// Data flow:
// Browser audio → WASM fingerprint generation → Send fingerprint → This handler → Database query → Return matches
func handleNewFingerprint(socket socketio.Conn, fingerprintData string) {
	logger := utils.GetLogger()
	ctx := context.Background()

	// Parse fingerprint data
	// Fingerprint is a map: address (uint32) → anchor time (uint32)
	// This is the same format used by the Shazam algorithm
	var data struct {
		Fingerprint map[uint32]uint32 `json:"fingerprint"`
	}
	if err := json.Unmarshal([]byte(fingerprintData), &data); err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "Failed to unmarshal fingerprint data.", slog.Any("error", err))
		return
	}

	// FindMatchesFGP = "Find Matches From Generated Fingerprint"
	// This queries the database and scores matches based on timing alignment
	matches, _, err := shazam.FindMatchesFGP(data.Fingerprint)
	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "failed to get matches.", slog.Any("error", err))
	}

	// Limit to top 10 matches to reduce payload size
	// Frontend only displays top results anyway
	jsonData, err := json.Marshal(matches)
	if len(matches) > 10 {
		jsonData, _ = json.Marshal(matches[:10])
	}

	if err != nil {
		err := xerrors.New(err)
		logger.ErrorContext(ctx, "failed to marshal matches.", slog.Any("error", err))
		return
	}

	// Send matches back to client
	socket.Emit("matches", string(jsonData))
}

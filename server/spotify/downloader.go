package spotify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"song/db"
	"song/shazam"
	"song/utils"
	"song/wav"
	"strings"
	"sync"
	"time"

	"github.com/fatih/color"

	"github.com/mdobak/go-xerrors"
)

const DELETE_SONG_FILE = true

var yellow = color.New(color.FgYellow)

func DlSingleTrack(url, savePath string) (int, error) {
	logger := utils.GetLogger()
	logger.Info("Getting track info", slog.String("url", url))
	trackInfo, err := TrackInfo(url)
	if err != nil {
		return 0, err
	}

	track := []Track{*trackInfo}

	logger.Info("Now downloading track")
	totalTracksDownloaded, err := dlTrack(track, savePath)
	if err != nil {
		return 0, err
	}

	return totalTracksDownloaded, nil
}

func DlPlaylist(url, savePath string) (int, error) {
	logger := utils.GetLogger()
	tracks, err := PlaylistInfo(url)
	if err != nil {
		return 0, err
	}

	time.Sleep(1 * time.Second)
	logger.Info("Now downloading playlist")
	totalTracksDownloaded, err := dlTrack(tracks, savePath)
	if err != nil {
		return 0, err
	}

	return totalTracksDownloaded, nil
}

func DlAlbum(url, savePath string) (int, error) {
	logger := utils.GetLogger()
	tracks, err := AlbumInfo(url)
	if err != nil {
		return 0, err
	}

	time.Sleep(1 * time.Second)
	logger.Info("Now downloading album")
	totalTracksDownloaded, err := dlTrack(tracks, savePath)
	if err != nil {
		return 0, err
	}

	return totalTracksDownloaded, nil
}

func dlTrack(tracks []Track, path string) (int, error) {
	var wg sync.WaitGroup
	var downloadedTracks []string
	var totalTracks int
	logger := utils.GetLogger()
	results := make(chan int, len(tracks))
	numCPUs := runtime.NumCPU()
	semaphore := make(chan struct{}, numCPUs)

	ctx := context.Background()


	db, err := db.NewDBClient()
	if err != nil {
		return 0, err
	}
	defer db.Close()

	for _, t := range tracks {
		wg.Add(1)
		go func(track Track) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() {
				<-semaphore
			}()

			trackCopy := &Track{
				Album:    track.Album,
				Artist:   track.Artist,
				Artists:  track.Artists,
				Duration: track.Duration,
				Title:    track.Title,
			}

			// check if song exists
			keyExists, err := SongKeyExists(utils.GenerateSongKey(trackCopy.Title, trackCopy.Artist))
			if err != nil {
				err := xerrors.New(err)
				logger.ErrorContext(ctx, "error checking song existence", slog.Any("error", err))
			}
			if keyExists {
				logMessage := fmt.Sprintf("'%s' by '%s' already exists.", trackCopy.Title, trackCopy.Artist)
				logger.Info(logMessage)
				return
			}

			ytID, err := getYTID(trackCopy)
			if ytID == "" || err != nil {
				logMessage := fmt.Sprintf("'%s' by '%s' could not be downloaded", trackCopy.Title, trackCopy.Artist)
				logger.ErrorContext(ctx, logMessage, slog.Any("error", xerrors.New(err)))
				return
			}

			trackCopy.Title, trackCopy.Artist = correctFilename(trackCopy.Title, trackCopy.Artist)
			fileName := fmt.Sprintf("%s - %s", trackCopy.Title, trackCopy.Artist)
			filePath := filepath.Join(path, fileName+".m4a")

			err = downloadYTaudio(ytID, path, filePath)
			if err != nil {
				logMessage := fmt.Sprintf("'%s' by '%s' could not be downloaded", trackCopy.Title, trackCopy.Artist)
				logger.ErrorContext(ctx, logMessage, slog.Any("error", xerrors.New(err)))
				return
			}

			err = ProcessAndSaveSong(filePath, trackCopy.Title, trackCopy.Artist, ytID)
			if err != nil {
				logMessage := fmt.Sprintf("Failed to process song ('%s' by '%s')", trackCopy.Title, trackCopy.Artist)
				logger.ErrorContext(ctx, logMessage, slog.Any("error", xerrors.New(err)))
				return
			}

			utils.DeleteFile(filepath.Join(path, fileName+".m4a"))

			wavFilePath := filepath.Join(path, fileName+".wav")

			if err := addTags(wavFilePath, *trackCopy); err != nil {
				logMessage := fmt.Sprintf("Error adding tags: %s", filePath+".wav")
				logger.ErrorContext(ctx, logMessage, slog.Any("error", xerrors.New(err)))

				return
			}

			if DELETE_SONG_FILE {
				utils.DeleteFile(wavFilePath)
			}

			logger.Info(fmt.Sprintf("'%s' by '%s' was downloaded", track.Title, track.Artist))
			downloadedTracks = append(downloadedTracks, fmt.Sprintf("%s, %s", track.Title, track.Artist))
			results <- 1
		}(t)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	for range results {
		totalTracks++
	}

	logger.Info(fmt.Sprintf("Total tracks downloaded: %d", totalTracks))
	return totalTracks, nil

}
func downloadYTaudio(id, path, filePath string) error {
	logger := utils.GetLogger()

	dir, err := os.Stat(path)
	if err != nil {
		logger.Error("Error accessing path", slog.Any("error", err))
		return err
	}
	if !dir.IsDir() {
		return errors.New("the path is not valid (not a dir)")
	}

	videoURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", id)
	baseFilePath := strings.TrimSuffix(filePath, ".m4a")

	for _, ext := range []string{".m4a", ".webm", ".opus", ".mp4"} {
		testPath := baseFilePath + ext
		if fileInfo, err := os.Stat(testPath); err == nil && fileInfo.Size() == 0 {
			os.Remove(testPath)
			logger.Info("Removed empty file before download", slog.String("path", testPath))
		}
	}

	args := []string{
		"--format", "bestaudio[ext=m4a]/bestaudio/best",
		"--force-overwrites",
		"--no-continue",
		"--extractor-args", "youtube:player_client=android,ios",
		"--extractor-args", "youtube:player_skip=webpage,configs",
		"--extractor-args", "youtube:skip=dash,hls",
		"--no-check-certificate",
		"--output", baseFilePath + ".%(ext)s",
		"--no-playlist",
		"--extractor-retries", "5",
		"--socket-timeout", "30",
		"--retries", "5",
		"--sleep-interval", "1",
		"--max-sleep-interval", "3",
	}


	args = append(args, videoURL)

	cmd := exec.Command("yt-dlp", args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	logger.Info("Executing yt-dlp", slog.String("command", cmd.String()))

	err = cmd.Run()
	if err != nil {
		
				return fmt.Errorf("yt-dlp error: %v, stderr: %s", err, stderr.String())
			}
		
	

	var finalFilePath string
	possibleExtensions := []string{".m4a", ".webm", ".opus", ".mp4"}

	for _, ext := range possibleExtensions {
		testPath := baseFilePath + ext
		if fileInfo, err := os.Stat(testPath); err == nil && fileInfo.Size() > 0 {
			finalFilePath = testPath
			if testPath != filePath {
				if err := os.Rename(testPath, filePath); err != nil {
					logger.Warn("Could not rename file",
						slog.String("from", testPath),
						slog.String("to", filePath))
					finalFilePath = testPath
				} else {
					finalFilePath = filePath
				}
			}
			break
		}
	}

	if finalFilePath == "" {
		logger.Error("Downloaded file not found. yt-dlp may have exited cleanly but failed to download.",
			slog.String("basePath", baseFilePath),
			slog.String("videoID", id),
			slog.String("yt-dlp_stderr", stderr.String()),
			slog.String("yt-dlp_stdout", stdout.String()))
		return errors.New("download failed: file not created or empty")
	}

	fileInfo, _ := os.Stat(finalFilePath)
	logger.Info("Successfully downloaded audio",
		slog.String("id", id),
		slog.Int64("size", fileInfo.Size()),
		slog.String("path", finalFilePath))

	return nil
}

func addTags(file string, track Track) error {
	logger := utils.GetLogger()
	// Create a temporary file name by appending "2" before the extension
	tempFile := file
	index := strings.Index(file, ".wav")
	if index != -1 {
		baseName := tempFile[:index]       // Filename without extension ('/path/to/title - artist')
		tempFile = baseName + "2" + ".wav" // Temporary filename ('/path/to/title - artist2.wav')
	}

	// Execute FFmpeg command to add metadata tags
	cmd := exec.Command(
		"ffmpeg",
		"-i", file, // Input file path
		"-c", "copy",
		"-metadata", fmt.Sprintf("album_artist=%s", track.Artist),
		"-metadata", fmt.Sprintf("title=%s", track.Title),
		"-metadata", fmt.Sprintf("artist=%s", track.Artist),
		"-metadata", fmt.Sprintf("album=%s", track.Album),
		tempFile, // Output file path (temporary)
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		logger.Error("Failed to add tags", slog.Any("error", err), slog.String("output", string(out)))
		return fmt.Errorf("failed to add tags: %v, output: %s", err, string(out))
	}

	// Rename the temporary file to the original filename
	if err := os.Rename(tempFile, file); err != nil {
		logger.Error("Failed to rename file", slog.Any("error", err))
		return fmt.Errorf("failed to rename file: %v", err)
	}

	return nil
}

func ProcessAndSaveSong(songFilePath, songTitle, songArtist, ytID string) error {
	logger := utils.GetLogger()
	dbclient, err := db.NewDBClient()
	if err != nil {
		logger.Error("Failed to create DB client", slog.Any("error", err))
		return err
	}
	defer dbclient.Close()

	wavFilePath, err := wav.ConvertToWAV(songFilePath, 1)
	if err != nil {
		logger.Error("Failed to convert to WAV", slog.Any("error", err))
		return err
	}

	wavInfo, err := wav.ReadWavInfo(wavFilePath)
	if err != nil {
		logger.Error("Failed to read WAV info", slog.Any("error", err))
		return err
	}

	samples, err := wav.WavBytesToSamples(wavInfo.Data)
	if err != nil {
		logger.Error("Error converting WAV bytes to samples", slog.Any("error", err))
		return fmt.Errorf("error converting wav bytes to float64: %v", err)
	}

	spectro, err := shazam.Spectrogram(samples, wavInfo.SampleRate)
	if err != nil {
		logger.Error("Error creating spectrogram", slog.Any("error", err))
		return fmt.Errorf("error creating spectrogram: %v", err)
	}

	songID, err := dbclient.RegisterSong(songTitle, songArtist, ytID)
	if err != nil {
		logger.Error("Failed to register song", slog.Any("error", err))
		return err
	}

	peaks := shazam.ExtractPeaks(spectro, wavInfo.Duration)
	fingerprints := shazam.Fingerprint(peaks, songID)

	err = dbclient.StoreFingerprints(fingerprints)
	if err != nil {
		dbclient.DeleteSongByID(songID)
		logger.Error("Failed to store fingerprints", slog.Any("error", err))
		return fmt.Errorf("error storing fingerprint: %v", err)
	}

	logger.Info(fmt.Sprintf("Fingerprint for %v by %v saved in DB successfully", songTitle, songArtist))
	return nil
}

func getYTID(trackCopy *Track) (string, error) {
	ytID, err := GetYoutubeId(*trackCopy)
	if ytID == "" || err != nil {
		return "", err
	}

	return ytID, nil
}

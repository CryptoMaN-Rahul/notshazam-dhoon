package spotify

import (
	"bytes"
	"fmt"
	"os/exec"

	"net/http"

	"strings"
)

const developerKey = ""

var httpClient = &http.Client{}
var durationMatchThreshold = 5

type SearchResult struct {
	Title, Uploader, URL, Duration, ID string
	Live                               bool
	SourceName                         string
	Extra                              []string
}

func GetYoutubeId(track Track) (string, error) {
	songDurationInSeconds := track.Duration

	// Try with both title and artist first
	ytID, err := searchYoutube(track.Title, track.Artist, songDurationInSeconds)
	if err == nil {
		return ytID, nil
	}

	return "", fmt.Errorf("could not find song: %s by %s", track.Title, track.Artist)
}

func searchYoutube(title, artist string, durationInSeconds int) (string, error) {
	var searchQuery string
	if artist != "" {
		searchQuery = fmt.Sprintf("ytsearch1:%s %s", title, artist)
	} else {
		searchQuery = fmt.Sprintf("ytsearch1:%s", title)
	}

	args := []string{
		"--print", "id",
		"--skip-download",
		"--no-warnings",
		"--extractor-args", "youtube:player_client=android,ios,web",
		"--extractor-args", "youtube:player_skip=webpage,configs",
		"--extractor-args", "youtube:skip=dash,hls",
		"--no-check-certificate",
	}

	

	args = append(args, searchQuery)

	cmd := exec.Command("yt-dlp", args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		
		
			return "", fmt.Errorf("yt-dlp search failed: %v, stderr: %s", err, stderr.String())
		
	}

	videoID := strings.TrimSpace(stdout.String())

	if videoID == "" {
		return "", fmt.Errorf("no video ID found")
	}

	return videoID, nil
}

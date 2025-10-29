package shazam

import (
	"fmt"
	"math"
	"song/db"
	"song/utils"
	"sort"
	"time"
)

type Match struct {
	SongId     uint32
	SongTitle  string
	SongArtist string
	YoutubeID  string
	Timestamp  uint32
	Score      float64
}

func FindMatches(audioSample []float64, audioDuration float64, sampleRate int) ([]Match, time.Duration, error) {
	startTime := time.Now()
	spectrogram, err := Spectrogram(audioSample, sampleRate)
	if err != nil {
		return nil, time.Since(startTime), fmt.Errorf("failed to generate spectrogram %v", err)

	}

	peaks := ExtractPeaks(spectrogram, audioDuration)

	sampleFingerprint := Fingerprint(peaks, utils.GenerateUniqueID())

	sampleFingerprintMap := make(map[uint32]uint32)
	for address, couple := range sampleFingerprint {
		sampleFingerprintMap[address] = couple.AnchorTimeMS
	}

	matches, _, err := FindMatchesFGP(sampleFingerprintMap)
	return matches, time.Since(startTime), err

}

func FindMatchesFGP(sampleFingerprintMap map[uint32]uint32) ([]Match, time.Duration, error) {

	starttime := time.Now()
	logger := utils.GetLogger()
	addresses := make([]uint32, 0, len(sampleFingerprintMap))

	for address := range sampleFingerprintMap {

		addresses = append(addresses, address)
	}

	db, err := db.NewDBClient()

	if err != nil {
		return nil, time.Since(starttime), err
	}
	defer db.Close()
	m, err := db.GetCouples(addresses)
	if err != nil {
		return nil, time.Since(starttime), err
	}
	matches := map[uint32][][2]uint32{}
	timestamps := map[uint32]uint32{}
	targetZones := map[uint32]map[uint32]int{}

	for address, couples := range m {
		for _, couple := range couples {
			matches[couple.SongID] = append(

				matches[couple.SongID],
				[2]uint32{sampleFingerprintMap[address], couple.AnchorTimeMS},
			)
			if existingTime, ok := timestamps[couple.SongID]; !ok || couple.AnchorTimeMS < existingTime {
				timestamps[couple.SongID] = couple.AnchorTimeMS
			}
			if _, ok := targetZones[couple.SongID]; !ok {
				targetZones[couple.SongID] = make(map[uint32]int)
			}
			targetZones[couple.SongID][couple.AnchorTimeMS]++

		}
	}

	scores := analyzeRelativeTiming(matches)

	var matchList []Match
	for songID, points := range scores {
		song, songExists, err := db.GetSongByID(songID)
		if !songExists {
			logger.Info(fmt.Sprintf("song with ID (%v) doesn't exist", songID))
			continue
		}
		if err != nil {
			logger.Info(fmt.Sprintf("failed to get song by ID (%v): %v", songID, err))
			continue
		}
		match := Match{songID, song.Title, song.Artist, song.YoutubeID, timestamps[songID], points}
		matchList = append(matchList, match)
	}
	sort.Slice(matchList, func(i, j int) bool {
		return matchList[i].Score > matchList[j].Score
	})

	return matchList, time.Since(starttime), nil
}

func analyzeRelativeTiming(matches map[uint32][][2]uint32) map[uint32]float64 {

	scores := make(map[uint32]float64)
	for songID, times := range matches {
		count := 0
		for i := 0; i < len(times); i++ {
			for j := i + 1; j < len(times); j++ {
				sampleDiff := math.Abs(float64(times[i][0] - times[j][0]))
				dbDiff := math.Abs(float64(times[i][1] - times[j][1]))
				if math.Abs(sampleDiff-dbDiff) < 100 {
					count++
				}
			}

		}
		scores[songID] = float64(count)

	}
	return scores

}

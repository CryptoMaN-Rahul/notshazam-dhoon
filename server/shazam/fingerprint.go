package shazam

import "song/models"

const (
	maxFreqBits    = 9
	maxDeltaBits   = 14
	targetZoneSize = 5
)

func Fingerprint(peaks []Peak, songID uint32) map[uint32]models.Couple {

	fingerprints := map[uint32]models.Couple{}

	for i, anchor := range peaks {
		for j := i + 1; j < len(peaks) && j <= i+targetZoneSize; j++ {
			target := peaks[j]
			address := createAddress(anchor, target)
			anchorTimeMS := uint32(anchor.Time * 1000)
			fingerprints[address] = models.Couple{anchorTimeMS, songID}
		}
	}
	return fingerprints
}

func createAddress(anchor Peak, target Peak) uint32 {

	anchorFreq := int(real(anchor.Freq))
	targetFreq := int(real(target.Freq))
	deltaMs := uint32((target.Time - anchor.Time) * 1000)

	address := uint32(anchorFreq<<23) | uint32(targetFreq<<14) | deltaMs
	return address
}

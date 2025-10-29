package db

import (
	"fmt"
	"song/models"
	"song/utils"
)

type DBClient interface {
	Close() error
	StoreFingerprints(fingerprints map[uint32]models.Couple) error
	GetCouples(addresses []uint32) (map[uint32][]models.Couple, error)
	TotalSongs() (int, error)
	RegisterSong(songTitle, songArtist, ytID string) (uint32, error)
	GetSong(filterKey string, value interface{}) (Song, bool, error)
	GetSongByID(songID uint32) (Song, bool, error)
	GetSongByYTID(ytID string) (Song, bool, error)
	GetSongByKey(key string) (Song, bool, error)
	DeleteSongByID(songID uint32) error
	DeleteCollection(collectionName string) error
}

type Song struct {
	Title     string
	Artist    string
	YoutubeID string
}

var DBtype = utils.GetEnv("DB_TYPE", "sqlite")

func NewDBClient() (DBClient, error) {
	switch DBtype {
	case "sqlite":
		return NewSqliteClient("db/db.sqlite")
	default:
		return nil, fmt.Errorf("unsupported db type %s", DBtype)

	}

}

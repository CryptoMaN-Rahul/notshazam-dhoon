package db

import (
	"database/sql"
	"fmt"
	"song/models"
	"song/utils"
	"strings"

	"github.com/mattn/go-sqlite3"
	_ "github.com/mattn/go-sqlite3" // SQLite driver (imported for side effects)
)

type SQLiteClient struct {
	db *sql.DB
}

func NewSqliteClient(dataSourceName string) (*SQLiteClient, error) {
	if !strings.Contains(dataSourceName, "_busy_timeout") {
		if strings.Contains(dataSourceName, "?") {
			dataSourceName += "&_busy_timeout=5000"
		} else {
			dataSourceName += "?_busy_timeout=5000"
		}
	}

	db, err := sql.Open("sqlite3", dataSourceName)
	if err != nil {
		return nil, fmt.Errorf("error opening database: %v", err)
	}

	err = createTables(db)
	if err != nil {
		return nil, fmt.Errorf("error creating tables: %v", err)
	}
	return &SQLiteClient{db: db}, nil
}

func createTables(db *sql.DB) error {
	createSongsTable := `
	CREATE TABLE IF NOT EXISTS songs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL,
		artist TEXT NOT NULL,
		ytID TEXT,
		key TEXT NOT NULL UNIQUE
	);
	`

	createFingerPrintsTable := `
	CREATE TABLE IF NOT EXISTS fingerprints (
		address INTEGER NOT NULL,
		anchorTimeMs INTEGER NOT NULL,
		songID INTEGER NOT NULL,
		PRIMARY KEY (address, anchorTimeMs, songID)
	);
	`

	if _, err := db.Exec(createSongsTable); err != nil {
		return fmt.Errorf("error creating songs table: %v", err)
	}
	if _, err := db.Exec(createFingerPrintsTable); err != nil {
		return fmt.Errorf("error creating fingerprints table: %v", err)
	}
	return nil
}

func (db *SQLiteClient) Close() error {
	if db.db != nil {
		return db.db.Close()
	}
	return nil
}

func (db *SQLiteClient) StoreFingerprints(fingerprints map[uint32]models.Couple) error {
	tx, err := db.db.Begin()
	if err != nil {
		return fmt.Errorf("error starting transaction: %v", err)
	}

	stmt, err := tx.Prepare("INSERT OR REPLACE INTO fingerprints(address,anchorTimeMs,songID) VALUES(?,?,?)")
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("error preparing statement: %v", err)
	}
	defer stmt.Close()
	for address, couple := range fingerprints {
		if _, err := stmt.Exec(address, couple.AnchorTimeMS, couple.SongID); err != nil {
			tx.Rollback()
			return fmt.Errorf("error inserting fingerprint: %v", err)
		}
	}
	return tx.Commit()
}

func (db *SQLiteClient) GetCouples(addresses []uint32) (map[uint32][]models.Couple, error) {

	couples := make(map[uint32][]models.Couple)

	for _, address := range addresses {

		rows, err := db.db.Query("SELECT anchorTimeMs,songID FROM fingerprints WHERE address=?", address)
		if err != nil {
			return nil, fmt.Errorf("error querying database: %s", err)
		}

		var docCouples []models.Couple
		for rows.Next() {
			var couple models.Couple
			if err := rows.Scan(&couple.AnchorTimeMS, &couple.SongID); err != nil {
				return nil, fmt.Errorf("error scanning row: %s", err)
			}
			docCouples = append(docCouples, couple)
		}
		rows.Close()
		couples[address] = docCouples

	}
	return couples, nil
}

func (db *SQLiteClient) TotalSongs() (int, error) {
	var count int
	err := db.db.QueryRow("SELECT COUNT(*) FROM songs").Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (db *SQLiteClient) RegisterSong(songTitle, songArtist, ytID string) (uint32, error) {
	tx, err := db.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("error starting transaction: %s", err)
	}

	stmt, err := tx.Prepare("INSERT INTO songs (id, title, artist, ytID, key) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		tx.Rollback()
		return 0, fmt.Errorf("error preparing statement: %s", err)
	}
	defer stmt.Close()

	songID := utils.GenerateUniqueID()
	songKey := utils.GenerateSongKey(songTitle, songArtist) // "title---artist"

	if _, err := stmt.Exec(songID, songTitle, songArtist, ytID, songKey); err != nil {
		tx.Rollback()
		// Type assertion to check if it's a constraint violation
		if sqliteErr, ok := err.(sqlite3.Error); ok && sqliteErr.Code == sqlite3.ErrConstraint {
			return 0, fmt.Errorf("song with ytID or key already exists: %v", err)
		}
		return 0, fmt.Errorf("failed to register song: %v", err)
	}

	return songID, tx.Commit()
}

var sqlitefilterKeys = "id | ytID | key"

func (s *SQLiteClient) GetSong(filterKey string, value interface{}) (Song, bool, error) {
	// Validate filter key against whitelist
	if !strings.Contains(sqlitefilterKeys, filterKey) {
		return Song{}, false, fmt.Errorf("invalid filter key")
	}

	// Build query (safe because filterKey is validated)
	query := fmt.Sprintf("SELECT title, artist, ytID FROM songs WHERE %s = ?", filterKey)

	row := s.db.QueryRow(query, value)

	var song Song
	err := row.Scan(&song.Title, &song.Artist, &song.YoutubeID)
	if err != nil {
		if err == sql.ErrNoRows {
			// Not found is not an error - return false
			return Song{}, false, nil
		}
		return Song{}, false, fmt.Errorf("failed to retrieve song: %s", err)
	}

	return song, true, nil
}

// Convenience methods that call GetSong with specific filters
func (db *SQLiteClient) GetSongByID(songID uint32) (Song, bool, error) {
	return db.GetSong("id", songID)
}

func (db *SQLiteClient) GetSongByYTID(ytID string) (Song, bool, error) {
	return db.GetSong("ytID", ytID)
}

func (db *SQLiteClient) GetSongByKey(key string) (Song, bool, error) {
	return db.GetSong("key", key)
}

func (db *SQLiteClient) DeleteSongByID(songID uint32) error {
	_, err := db.db.Exec("DELETE FROM songs WHERE id=?", songID)
	if err != nil {
		return fmt.Errorf("failed to delete song %v", err)
	}
	return nil
}

func (db *SQLiteClient) DeleteCollection(collectionName string) error {
	_, err := db.db.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s", collectionName))
	if err != nil {
		return fmt.Errorf("failed to delete collection %v", err)
	}
	return nil
}

package spamcheck

import (
	"marlinstash/pipelines"
	"marlinstash/pipelines/parsers"
	"marlinstash/types"
	"regexp"
	"time"

	"github.com/go-pg/pg/v10"
	log "github.com/sirupsen/logrus"
)

type Pipeline struct {
	spdlog          *parsers.SpdlogParser
	spamcheckParser *regexp.Regexp
}

func NewPipeline(logLocation *time.Location) *Pipeline {
	return &Pipeline{
		parsers.NewSpdlogParser(logLocation),
		regexp.MustCompile("Spam checked message: ([0-9]+)"),
	}
}

type Spamcheck struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId string
}

type ArchivedSpamcheck struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId string
}

// ParseMessage returns the message id of a "Spam checked message" log message
func (p *Pipeline) ParseMessage(msg string) (messageId string, ok bool) {
	parts := p.spamcheckParser.FindStringSubmatch(msg)
	if len(parts) != 2 {
		return "", false
	}
	return parts[1], true
}

func (p *Pipeline) Setup(db *pg.DB) error {
	return pipelines.ApplyMigrations(db, "spamcheck", spamcheckMigrations[:], uint64(len(spamcheckMigrations)))
}

func (p *Pipeline) ProcessEntry(db *pg.DB, entry *types.EntryLine) error {
	ts, level, location, msg, err := p.spdlog.Parse(entry.Message)
	if err != nil {
		// Ignore parse error
		log.Debug("Dropped entry: ", entry.Message, err)
		return nil
	}

	messageId, ok := p.ParseMessage(msg)
	if !ok {
		return nil
	}

	obj := &Spamcheck{
		entry.Host,
		entry.Inode,
		entry.Offset,
		ts,
		level,
		location,
		messageId,
	}
	_, err = db.Model(obj).
		OnConflict("DO NOTHING").
		Insert()
	return err
}

func (p *Pipeline) Archive(tx *pg.Tx, service string, host string, inode uint64, keepCopy bool) error {
	if keepCopy {
		_, err := tx.Exec("INSERT INTO archived_spamchecks SELECT * FROM spamchecks WHERE host = ? AND inode = ?;", host, inode)
		if err != nil {
			return err
		}
	}

	_, err := tx.Exec("DELETE FROM spamchecks WHERE host = ? AND inode = ?;", host, inode)
	return err
}

func (p *Pipeline) Prune(db *pg.DB, olderThan time.Time) (int, error) {
	deleted := 0
	for _, table := range []string{"spamchecks", "archived_spamchecks"} {
		res, err := db.Exec("DELETE FROM "+table+" WHERE ts < ?", olderThan)
		if err != nil {
			return deleted, err
		}
		deleted += res.RowsAffected()
	}
	return deleted, nil
}

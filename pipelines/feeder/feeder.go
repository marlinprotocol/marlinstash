package feeder

import (
	"marlinstash/pipelines"
	"marlinstash/pipelines/parsers"
	"marlinstash/types"
	"regexp"
	"strconv"
	"time"

	"github.com/go-pg/pg/v10"
	log "github.com/sirupsen/logrus"
)

type Pipeline struct {
	spdlog        *parsers.SpdlogParser
	msgSendParser *regexp.Regexp
}

func NewPipeline(logLocation *time.Location) *Pipeline {
	return &Pipeline{
		parsers.NewSpdlogParser(logLocation),
		regexp.MustCompile("Sending message ([0-9]+) to (\\w+)"),
	}
}

type MsgSend struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId uint64
	Cluster   string
}

type ArchivedMsgSend struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId uint64
	Cluster   string
}


func (p *Pipeline) Setup(db *pg.DB) error {
	return pipelines.ApplyMigrations(db, "feeder", feederMigrations[:], uint64(len(feederMigrations)))
}

func (p *Pipeline) ProcessEntry(db *pg.DB, entry *types.EntryLine) error {
	ts, level, location, msg, err := p.spdlog.Parse(entry.Message)
	if err != nil {
		// Ignore parse error
		log.Debug("Dropped entry: ", entry.Message, err)
		return nil
	}

	parts := p.msgSendParser.FindStringSubmatch(msg)
	if len(parts) == 3 {
		parts = parts[1:]
		msgid, err := strconv.ParseUint(parts[0], 10, 64)
		if err != nil {
			// Ignore parse error
			log.Debug("Dropped entry: ", msg, err)
			return nil
		}
		obj := &MsgSend{
			entry.Host,
			entry.Inode,
			entry.Offset,
			ts,
			level,
			location,
			msgid,
			parts[1],
		}
		_, err = db.Model(obj).
			OnConflict("DO NOTHING").
			Insert()
		if err != nil {
			return err
		}
	}

	return nil
}

func (p *Pipeline) Archive(tx *pg.Tx, service string, host string, inode uint64, keepCopy bool) error {
	if keepCopy {
		_, err := tx.Query(&ArchivedMsgSend{}, "INSERT INTO archived_msg_sends SELECT * FROM msg_sends WHERE host = ? AND inode = ?;", host, inode)
		if err != nil {
			return err
		}
	}

	_, err := tx.Query(&ArchivedMsgSend{}, "DELETE FROM msg_sends WHERE host = ? AND inode = ?;", host, inode)
	return err
}

func (p *Pipeline) Prune(db *pg.DB, olderThan time.Time) (int, error) {
	deleted := 0
	for _, table := range []string{"msg_sends", "archived_msg_sends"} {
		res, err := db.Exec("DELETE FROM "+table+" WHERE ts < ?", olderThan)
		if err != nil {
			return deleted, err
		}
		deleted += res.RowsAffected()
	}
	return deleted, nil
}

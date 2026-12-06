package probe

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
	msgRecvParser *regexp.Regexp
}

func NewPipeline(logLocation *time.Location) *Pipeline {
	return &Pipeline{
		parsers.NewSpdlogParser(logLocation),
		regexp.MustCompile("Msg log: ([0-9]+), cluster: (\\w+), relay: ([^\\s]+)"),
	}
}

type MsgRecv struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId uint64
	Cluster   string
	Relay     string
}

type ArchivedMsgRecv struct {
	Host      string
	Inode     uint64
	Offset    uint64
	Ts        time.Time
	Level     string
	Location  string
	MessageId uint64
	Cluster   string
	Relay     string
}

func (p *Pipeline) Setup(db *pg.DB) error {
	return pipelines.ApplyMigrations(db, "probe", probeMigrations[:], uint64(len(probeMigrations)))
}

func (p *Pipeline) ProcessEntry(db *pg.DB, entry *types.EntryLine) error {
	ts, level, location, msg, err := p.spdlog.Parse(entry.Message)
	if err != nil {
		// Ignore parse error
		log.Info("Dropped entry: ", entry.Message, err)
		return nil
	}

	parts := p.msgRecvParser.FindStringSubmatch(msg)
	if len(parts) == 4 {
		parts = parts[1:]
		msgid, err := strconv.ParseUint(parts[0], 10, 64)
		if err != nil {
			// Ignore parse error
			log.Info("Dropped entry: ", msg, err)
			return nil
		}
		obj := &MsgRecv{
			entry.Host,
			entry.Inode,
			entry.Offset,
			ts,
			level,
			location,
			msgid,
			parts[1],
			parts[2],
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
		_, err := tx.Query(&ArchivedMsgRecv{}, "INSERT INTO archived_msg_recvs SELECT * FROM msg_recvs WHERE host = ? AND inode = ?;", host, inode)
		if err != nil {
			return err
		}
	}

	_, err := tx.Query(&ArchivedMsgRecv{}, "DELETE FROM msg_recvs WHERE host = ? AND inode = ?;", host, inode)
	return err
}

func (p *Pipeline) Prune(db *pg.DB, olderThan time.Time) (int, error) {
	deleted := 0
	for _, table := range []string{"msg_recvs", "archived_msg_recvs"} {
		res, err := db.Exec("DELETE FROM "+table+" WHERE ts < ?", olderThan)
		if err != nil {
			return deleted, err
		}
		deleted += res.RowsAffected()
	}
	return deleted, nil
}

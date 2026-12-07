package crawler

import (
	"marlinstash/pipelines"
	"marlinstash/pipelines/parsers"
	"marlinstash/types"
	"regexp"
	"strings"
	"time"

	"github.com/go-pg/pg/v10"
	log "github.com/sirupsen/logrus"
)

type Pipeline struct {
	spdlog        *parsers.SpdlogParser
	clusterParser *regexp.Regexp
	relayParser   *regexp.Regexp
}

func NewPipeline(logLocation *time.Location) *Pipeline {
	return &Pipeline{
		parsers.NewSpdlogParser(logLocation),
		regexp.MustCompile("New cluster: (0x[[:xdigit:]]{40}), (\\d+\\.\\d+\\.\\d+\\.\\d+:\\d+)"),
		regexp.MustCompile("New peer: (0x[[:xdigit:]]{40}), (\\d+\\.\\d+\\.\\d+\\.\\d+:\\d+)"),
	}
}

type Cluster struct {
	Host     string
	Inode    uint64
	Offset   uint64
	Ts       time.Time
	Level    string
	Location string
	Ip       string
	Cluster  string
}

type ArchivedCluster struct {
	Host     string
	Inode    uint64
	Offset   uint64
	Ts       time.Time
	Level    string
	Location string
	Ip       string
	Cluster  string
}

type Relay struct {
	Host     string
	Inode    uint64
	Offset   uint64
	Ts       time.Time
	Level    string
	Location string
	Ip       string
	Cluster  string
}

type ArchivedRelay struct {
	Host     string
	Inode    uint64
	Offset   uint64
	Ts       time.Time
	Level    string
	Location string
	Ip       string
	Cluster  string
}

// Kind of a crawler log message
type Kind int

const (
	Unknown Kind = iota
	// "New cluster: <address>, <ip:port>", stored in clusters
	NewCluster
	// "New peer: <cluster address>, <ip:port>", stored in relays
	NewPeer
)

// ParseMessage reads the message part of a crawler log line. The address is
// returned in lowercase, readers of relays match it against lowercase addresses.
func (p *Pipeline) ParseMessage(msg string) (kind Kind, address string, ip string) {
	if parts := p.clusterParser.FindStringSubmatch(msg); len(parts) == 3 {
		return NewCluster, strings.ToLower(parts[1]), parts[2]
	}
	if parts := p.relayParser.FindStringSubmatch(msg); len(parts) == 3 {
		return NewPeer, strings.ToLower(parts[1]), parts[2]
	}
	return Unknown, "", ""
}

func (p *Pipeline) Setup(db *pg.DB) error {
	return pipelines.ApplyMigrations(db, "crawler", crawlerMigrations[:], uint64(len(crawlerMigrations)))
}

func (p *Pipeline) ProcessEntry(db *pg.DB, entry *types.EntryLine) error {
	ts, level, location, msg, err := p.spdlog.Parse(entry.Message)
	if err != nil {
		// Ignore parse error
		log.Debug("Dropped entry: ", entry.Message, err)
		return nil
	}

	var obj interface{}
	switch kind, address, ip := p.ParseMessage(msg); kind {
	case NewCluster:
		obj = &Cluster{entry.Host, entry.Inode, entry.Offset, ts, level, location, ip, address}
	case NewPeer:
		obj = &Relay{entry.Host, entry.Inode, entry.Offset, ts, level, location, ip, address}
	default:
		return nil
	}

	_, err = db.Model(obj).
		OnConflict("DO NOTHING").
		Insert()
	return err
}

func (p *Pipeline) Archive(tx *pg.Tx, service string, host string, inode uint64, keepCopy bool) error {
	for _, table := range []string{"clusters", "relays"} {
		if keepCopy {
			_, err := tx.Exec("INSERT INTO archived_"+table+" SELECT * FROM "+table+" WHERE host = ? AND inode = ?;", host, inode)
			if err != nil {
				return err
			}
		}

		_, err := tx.Exec("DELETE FROM "+table+" WHERE host = ? AND inode = ?;", host, inode)
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Pipeline) Prune(db *pg.DB, olderThan time.Time) (int, error) {
	deleted := 0
	for _, table := range []string{"clusters", "archived_clusters", "relays", "archived_relays"} {
		res, err := db.Exec("DELETE FROM "+table+" WHERE ts < ?", olderThan)
		if err != nil {
			return deleted, err
		}
		deleted += res.RowsAffected()
	}
	return deleted, nil
}

package db

import (
	"fmt"
	"marlinstash/types"
	"testing"
	"time"

	"github.com/go-pg/pg/v10"
)

const testCluster = "0xABCDEF0123456789abcdef0123456789ABCDEF01"
const testPeer = "0x0123456789ABCDEF0123456789abcdef01234567"

func crawlerLine(ts time.Time, kind string, address string, ip string) string {
	return fmt.Sprintf("[%s] [info] [crawler] New %s: %s, %s", ts.Format("2006-01-02 15:04:05.000"), kind, address, ip)
}

type relayRow struct {
	Host    string
	Inode   uint64
	Offset  uint64
	Ts      time.Time
	Ip      string
	Cluster string
}

func TestCrawler(t *testing.T) {
	opt := testOptions(t)
	db := pg.Connect(opt)
	defer db.Close()

	w := CreateWorker(opt, 0, time.UTC, false, false, make(chan bool))
	if err := w.setup(db); err != nil {
		t.Fatal(err)
	}
	// setup a second time, as on a restart, applies nothing more
	if err := w.setup(db); err != nil {
		t.Fatal(err)
	}

	ts := time.Date(2026, 12, 6, 7, 34, 1, 250e6, time.UTC)
	for i, msg := range []string{
		crawlerLine(ts, "cluster", testCluster, "10.0.0.1:8002"),
		crawlerLine(ts, "peer", testCluster, "10.0.0.2:8002"),
		crawlerLine(ts.Add(time.Second), "peer", testCluster, "10.0.0.3:8002"),
		crawlerLine(ts, "peer", testPeer, "10.0.0.4:8002"),
		"[2026-12-06 07:34:01.250] [info] [crawler] something else",
		"not a log line",
	} {
		entry := &types.EntryLine{Service: "crawler", Host: "h", Inode: 1, Offset: uint64(i + 1), Message: msg}
		if err := w.processEntry(db, entry); err != nil {
			t.Fatal(err)
		}
	}
	// a line read twice is stored once
	if err := w.processEntry(db, &types.EntryLine{Service: "crawler", Host: "h", Inode: 1, Offset: 2, Message: crawlerLine(ts, "peer", testCluster, "10.0.0.2:8002")}); err != nil {
		t.Fatal(err)
	}

	var relays []relayRow
	if _, err := db.Query(&relays, "SELECT host, inode, \"offset\", ts, ip, cluster FROM relays ORDER BY \"offset\""); err != nil {
		t.Fatal(err)
	}
	want := []relayRow{
		{"h", 1, 2, ts, "10.0.0.2:8002", "0xabcdef0123456789abcdef0123456789abcdef01"},
		{"h", 1, 3, ts.Add(time.Second), "10.0.0.3:8002", "0xabcdef0123456789abcdef0123456789abcdef01"},
		{"h", 1, 4, ts, "10.0.0.4:8002", "0x0123456789abcdef0123456789abcdef01234567"},
	}
	if len(relays) != len(want) {
		t.Fatalf("relays: %+v, want %+v", relays, want)
	}
	for i := range want {
		if relays[i].Host != want[i].Host || relays[i].Inode != want[i].Inode || relays[i].Offset != want[i].Offset ||
			!relays[i].Ts.Equal(want[i].Ts) || relays[i].Ip != want[i].Ip || relays[i].Cluster != want[i].Cluster {
			t.Fatalf("relays[%d]: %+v, want %+v", i, relays[i], want[i])
		}
	}

	var cluster, ip string
	if _, err := db.QueryOne(pg.Scan(&cluster, &ip), "SELECT cluster, ip FROM clusters"); err != nil {
		t.Fatal(err)
	}
	if cluster != "0xabcdef0123456789abcdef0123456789abcdef01" || ip != "10.0.0.1:8002" {
		t.Fatalf("clusters: %s %s", cluster, ip)
	}

	// the query of the staking UI backend: relays per cluster in a time range
	type perCluster struct {
		Cluster      string
		RelayerCount int
	}
	var counts []perCluster
	if _, err := db.Query(&counts, "SELECT cluster, COUNT(DISTINCT ip) AS relayer_count FROM relays WHERE ts BETWEEN ? AND ? GROUP BY cluster ORDER BY cluster",
		ts.Add(-time.Minute), ts.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[0].RelayerCount != 1 || counts[1].RelayerCount != 2 {
		t.Fatalf("relays per cluster: %+v", counts)
	}

	if offsetOf(t, db, "crawler", 1) != 6 {
		t.Fatal("offset not updated")
	}
	for _, index := range []string{"relays_ts_idx", "clusters_ts_idx"} {
		if !hasIndex(t, db, index) {
			t.Fatalf("%s missing", index)
		}
	}
	var version uint64
	if _, err := db.QueryOne(pg.Scan(&version), "SELECT version FROM migration_states WHERE component = 'crawler'"); err != nil {
		t.Fatal(err)
	}
	if version != 5 {
		t.Fatalf("crawler migration version %d, want 5", version)
	}
}

func TestCrawlerArchiveOnReset(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprint("archive_on_reset=", archive), func(t *testing.T) {
			opt := testOptions(t)
			db := pg.Connect(opt)
			defer db.Close()

			w := CreateWorker(opt, 0, time.UTC, false, archive, make(chan bool))
			if err := w.setup(db); err != nil {
				t.Fatal(err)
			}

			// crawler reads inodes 1 and 2, each with a cluster and a peer line
			now := time.Now()
			for inode := uint64(1); inode <= 2; inode++ {
				for offset, kind := range []string{"cluster", "peer"} {
					entry := &types.EntryLine{Service: "crawler", Host: "h", Inode: inode, Offset: uint64(offset + 1), Message: crawlerLine(now, kind, testCluster, "10.0.0.1:8002")}
					if err := w.processEntry(db, entry); err != nil {
						t.Fatal(err)
					}
				}
			}

			if _, err := w.resetInode(db, "crawler", "h", 1); err != nil {
				t.Fatal(err)
			}
			if offsetOf(t, db, "crawler", 1) != 0 || offsetOf(t, db, "crawler", 2) != 2 {
				t.Fatal("offsets not as expected after reset")
			}

			// rows of the reset file are deleted either way
			if count(t, db, "relays") != 1 || count(t, db, "clusters") != 1 {
				t.Fatal("rows of the reset file not deleted")
			}

			// and copied only with archive_on_reset
			want := 0
			if archive {
				want = 1
			}
			for _, table := range []string{"archived_relays", "archived_clusters"} {
				if got := count(t, db, table); got != want {
					t.Fatalf("%s rows: %d, want %d", table, got, want)
				}
			}
		})
	}
}

func TestSpamcheck(t *testing.T) {
	opt := testOptions(t)
	db := pg.Connect(opt)
	defer db.Close()

	w := CreateWorker(opt, 0, time.UTC, false, true, make(chan bool))
	if err := w.setup(db); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	for offset := uint64(1); offset <= 2; offset++ {
		entry := &types.EntryLine{Service: "spamcheck", Host: "h", Inode: 1, Offset: offset, Message: fmt.Sprintf("[%s] [info] [spamcheck] Spam checked message: %d", now.Format("2006-01-02 15:04:05.000"), offset*100)}
		if err := w.processEntry(db, entry); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, db, "spamchecks") != 2 {
		t.Fatal("spamchecks rows missing")
	}
	if !hasIndex(t, db, "spamchecks_ts_idx") {
		t.Fatal("spamchecks_ts_idx missing")
	}

	if _, err := w.resetInode(db, "spamcheck", "h", 1); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "spamchecks") != 0 || count(t, db, "archived_spamchecks") != 2 {
		t.Fatal("spamchecks not archived on reset")
	}
}

// A database on which crawler and spamcheck ran before the ts indexes were added
// is at version 4 and 2. Setup adds only the indexes and keeps the rows.
func TestCrawlerUpgrade(t *testing.T) {
	opt := testOptions(t)
	db := pg.Connect(opt)
	defer db.Close()

	w := CreateWorker(opt, 0, time.UTC, false, false, make(chan bool))
	if err := w.setup(db); err != nil {
		t.Fatal(err)
	}
	ts := time.Now()
	for i, msg := range []string{
		crawlerLine(ts, "peer", testCluster, "10.0.0.2:8002"),
		fmt.Sprintf("[%s] [info] [spamcheck] Spam checked message: 1", ts.Format("2006-01-02 15:04:05.000")),
	} {
		service := []string{"crawler", "spamcheck"}[i]
		if err := w.processEntry(db, &types.EntryLine{Service: service, Host: "h", Inode: 1, Offset: 1, Message: msg}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := db.Exec("DROP INDEX relays_ts_idx; DROP INDEX clusters_ts_idx; DROP INDEX spamchecks_ts_idx; " +
		"UPDATE migration_states SET version = 4 WHERE component = 'crawler'; " +
		"UPDATE migration_states SET version = 2 WHERE component = 'spamcheck'"); err != nil {
		t.Fatal(err)
	}
	if err := w.setup(db); err != nil {
		t.Fatal(err)
	}
	for _, index := range []string{"relays_ts_idx", "clusters_ts_idx", "spamchecks_ts_idx"} {
		if !hasIndex(t, db, index) {
			t.Fatalf("%s missing after upgrade", index)
		}
	}
	if count(t, db, "relays") != 1 || count(t, db, "spamchecks") != 1 {
		t.Fatal("rows lost on upgrade")
	}
}

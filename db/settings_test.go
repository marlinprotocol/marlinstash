package db

import (
	"fmt"
	"marlinstash/types"
	"testing"
	"time"

	"github.com/go-pg/pg/v10"
)

func feederLine(ts time.Time, msgid int) string {
	return fmt.Sprintf("[%s] [info] [feeder] Sending message %d to 0xabc", ts.Format("2006-01-02 15:04:05.000"), msgid)
}

func offsetOf(t *testing.T, db *pg.DB, service string, inode uint64) uint64 {
	t.Helper()
	var offset uint64
	if _, err := db.QueryOne(pg.Scan(&offset), "SELECT \"offset\" FROM inode_offsets WHERE service = ? AND host = 'h' AND inode = ?", service, inode); err != nil {
		t.Fatal(err)
	}
	return offset
}

func TestStoreEntryLines(t *testing.T) {
	for _, store := range []bool{false, true} {
		t.Run(fmt.Sprint("store_entry_lines=", store), func(t *testing.T) {
			opt := testOptions(t)
			db := pg.Connect(opt)
			defer db.Close()

			w := CreateWorker(opt, 0, time.Local, store, false, make(chan bool))
			if err := w.setup(db); err != nil {
				t.Fatal(err)
			}
			// table is there either way
			if !hasColumn(t, db, "entry_lines", "message") {
				t.Fatal("entry_lines missing")
			}

			now := time.Now()
			for _, entry := range []*types.EntryLine{
				{Service: "probe", Host: "h", Inode: 1, Offset: 10, Message: probeLine(now, 1)},
				{Service: "probe", Host: "h", Inode: 1, Offset: 20, Message: "not a log line"},
				{Service: "feeder", Host: "h", Inode: 2, Offset: 30, Message: feederLine(now, 2)},
			} {
				if err := w.processEntry(db, entry); err != nil {
					t.Fatal(err)
				}
			}

			want := 0
			if store {
				want = 3
			}
			if n := count(t, db, "entry_lines"); n != want {
				t.Fatalf("entry_lines rows: %d, want %d", n, want)
			}
			// pipelines and offsets are the same either way
			if count(t, db, "msg_recvs") != 1 || count(t, db, "msg_sends") != 1 {
				t.Fatal("pipeline rows missing")
			}
			if offsetOf(t, db, "probe", 1) != 20 || offsetOf(t, db, "feeder", 2) != 30 {
				t.Fatal("offset not updated")
			}
		})
	}
}

func TestArchiveOnReset(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprint("archive_on_reset=", archive), func(t *testing.T) {
			opt := testOptions(t)
			db := pg.Connect(opt)
			defer db.Close()

			w := CreateWorker(opt, 0, time.Local, true, archive, make(chan bool))
			if err := w.setup(db); err != nil {
				t.Fatal(err)
			}

			// probe reads inodes 1 and 2, feeder inodes 3 and 4
			now := time.Now()
			for inode := uint64(1); inode <= 4; inode++ {
				service, line := "probe", probeLine
				if inode > 2 {
					service, line = "feeder", feederLine
				}
				for offset := uint64(1); offset <= 2; offset++ {
					entry := &types.EntryLine{Service: service, Host: "h", Inode: inode, Offset: offset, Message: line(now, int(inode*10+offset))}
					if err := w.processEntry(db, entry); err != nil {
						t.Fatal(err)
					}
				}
			}

			for service, inode := range map[string]uint64{"probe": 1, "feeder": 3} {
				inodeOffset, err := w.resetInode(db, service, "h", inode)
				if err != nil {
					t.Fatal(err)
				}
				if inodeOffset.Offset != 0 || offsetOf(t, db, service, inode) != 0 {
					t.Fatalf("offset of %s not reset", service)
				}
			}
			if offsetOf(t, db, "probe", 2) != 2 || offsetOf(t, db, "feeder", 4) != 2 {
				t.Fatal("offset of another file changed")
			}

			// rows of the reset files are deleted either way
			if n := count(t, db, "entry_lines"); n != 4 {
				t.Fatalf("entry_lines rows left: %d, want 4", n)
			}
			if count(t, db, "msg_recvs") != 2 || count(t, db, "msg_sends") != 2 {
				t.Fatal("rows of the reset files not deleted")
			}

			// and copied only with archive_on_reset
			want := map[string]int{"archived_entry_lines": 0, "archived_msg_recvs": 0, "archived_msg_sends": 0}
			if archive {
				want = map[string]int{"archived_entry_lines": 4, "archived_msg_recvs": 2, "archived_msg_sends": 2}
			}
			for table, n := range want {
				if got := count(t, db, table); got != n {
					t.Fatalf("%s rows: %d, want %d", table, got, n)
				}
			}
		})
	}
}

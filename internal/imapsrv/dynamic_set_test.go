package imapsrv

import (
	"context"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
)

func TestDynamicStarSets(t *testing.T) {
	uidStar := imap.UIDSet{{Start: 0, Stop: 0}}
	uidSet := &uidStar
	seqSet := imap.SeqSet{{Start: 0, Stop: 0}}

	t.Run("store", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			set  imap.NumSet
		}{
			{"seq-star", seqSet},
			{"uid-star", uidStar},
		} {
			t.Run(tc.name, func(t *testing.T) {
				se, _, _, _ := newIMAPTest(t, map[int64][]string{42: {}})
				storeFlags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}
				if err := se.Store(nil, tc.set, storeFlags, nil); err != nil {
					t.Fatal(err)
				}
				if !containsFlag(meta_flags(t, se, 42), imap.FlagSeen) {
					t.Fatalf("STORE %v did not touch message 42", tc.set)
				}
			})
		}
	})

	t.Run("expunge", func(t *testing.T) {
		se, meta, _, _ := newIMAPTest(t, map[int64][]string{42: {`\Deleted`}})
		writer := &recordingExpungeWriter{}
		if err := se.expunge(context.Background(), writer, uidSet); err != nil {
			t.Fatal(err)
		}
		if len(writer.seqs) != 1 || writer.seqs[0] != 1 {
			t.Fatalf("UID EXPUNGE * responses = %v", writer.seqs)
		}
		if len(meta.rows) != 0 {
			t.Fatalf("UID EXPUNGE * left rows: %+v", meta.rows)
		}
	})

	t.Run("copy", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			set  imap.NumSet
		}{
			{"seq-star", seqSet},
			{"uid-star", uidStar},
		} {
			t.Run(tc.name, func(t *testing.T) {
				se, meta, _, _ := newIMAPTest(t, map[int64][]string{42: {}})
				data, err := se.Copy(tc.set, "Archive")
				if err != nil {
					t.Fatal(err)
				}
				if data == nil || !data.SourceUIDs.Contains(imap.UID(42)) ||
					!data.DestUIDs.Contains(imap.UID(100)) {
					t.Fatalf("COPY %v data = %+v", tc.set, data)
				}
				if len(meta.rows) != 2 {
					t.Fatalf("COPY %v row count = %d", tc.set, len(meta.rows))
				}
			})
		}
	})

	t.Run("move", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			set  imap.NumSet
		}{
			{"seq-star", seqSet},
			{"uid-star", uidStar},
		} {
			t.Run(tc.name, func(t *testing.T) {
				se, meta, _, _ := newIMAPTest(t, map[int64][]string{42: {}})
				writer := &recordingMoveWriter{}
				if err := se.move(context.Background(), writer, tc.set, "Archive"); err != nil {
					t.Fatal(err)
				}
				if len(meta.rows) != 1 {
					t.Fatalf("MOVE %v row count = %d", tc.set, len(meta.rows))
				}
				for _, row := range meta.rows {
					if row.Folder != "Archive" {
						t.Fatalf("MOVE %v left message %d in %s", tc.set, row.ID, row.Folder)
					}
				}
			})
		}
	})

	t.Run("search", func(t *testing.T) {
		se, _, _, _ := newIMAPTest(t, map[int64][]string{42: {}})
		uids := imap.UIDSet(*uidSet)
		data, err := se.Search(imapserver.NumKindUID, &imap.SearchCriteria{UID: []imap.UIDSet{uids}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := data.AllUIDs()
		if len(got) != 1 || got[0] != imap.UID(42) {
			t.Fatalf("UID SEARCH * = %v", data.All)
		}
	})
}

func TestOneStarControl(t *testing.T) {
	uidStar := imap.UIDSet{{Start: imap.UID(1), Stop: 0}}
	seqSet := imap.SeqSet{{Start: 1, Stop: 0}}

	se, _, _, _ := newIMAPTest(t, map[int64][]string{1: {}, 42: {}})
	storeFlags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}
	if err := se.Store(nil, seqSet, storeFlags, nil); err != nil {
		t.Fatal(err)
	}
	if !containsFlag(meta_flags(t, se, 1), imap.FlagSeen) || !containsFlag(meta_flags(t, se, 42), imap.FlagSeen) {
		t.Fatal("STORE 1:* did not match all messages")
	}

	data, err := se.Copy(uidStar, "Archive")
	if err != nil {
		t.Fatal(err)
	}
	if !data.SourceUIDs.Contains(imap.UID(1)) || !data.SourceUIDs.Contains(imap.UID(42)) {
		t.Fatalf("UID COPY 1:* data = %+v", data)
	}
}

func meta_flags(t *testing.T, se *session, id int64) []string {
	t.Helper()
	m, err := se.s.messages.GetMessage(context.Background(), se.email, id)
	if err != nil {
		t.Fatal(err)
	}
	return m.Flags
}

func TestSearchNestedDynamicUIDStar(t *testing.T) {
	se, _, _, _ := newIMAPTest(t, map[int64][]string{42: {}})
	criteria := &imap.SearchCriteria{
		Not: []imap.SearchCriteria{{UID: []imap.UIDSet{{{Start: 0, Stop: 0}}}}},
	}
	data, err := se.Search(imapserver.NumKindUID, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := data.AllUIDs(); len(got) != 0 {
		t.Fatalf("nested NOT UID * matched UIDs: %v", got)
	}

	criteria = &imap.SearchCriteria{
		Or: [][2]imap.SearchCriteria{
			{
				{UID: []imap.UIDSet{{{Start: 0, Stop: 0}}}},
				{UID: []imap.UIDSet{{{Start: 999, Stop: 999}}}},
			},
		},
	}
	data, err = se.Search(imapserver.NumKindUID, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := data.AllUIDs()
	if len(got) != 1 || got[0] != imap.UID(42) {
		t.Fatalf("nested OR UID * did not match max UID: %v", got)
	}
}

func TestSearchSeparateSetCriteriaAreANDed(t *testing.T) {
	se, _, _, _ := newIMAPTest(t, map[int64][]string{1: {}, 42: {}})
	criteria := &imap.SearchCriteria{
		SeqNum: []imap.SeqSet{{{Start: 1, Stop: 1}}, {{Start: 1, Stop: 0}}},
	}
	data, err := se.Search(imapserver.NumKindSeq, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := data.AllSeqNums(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("separate SeqNum criteria should AND to seq 1, got %v", got)
	}

	criteria = &imap.SearchCriteria{
		UID: []imap.UIDSet{{{Start: imap.UID(1), Stop: imap.UID(1)}}, {{Start: imap.UID(1), Stop: 0}}},
	}
	data, err = se.Search(imapserver.NumKindUID, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := data.AllUIDs()
	if len(got) != 1 || got[0] != imap.UID(1) {
		t.Fatalf("separate UID criteria should AND to UID 1, got %v", got)
	}

	// Two disjoint standalone keys are ANDed to nothing, while multiple ranges
	// inside a single sequence-set are ORed.
	criteria = &imap.SearchCriteria{
		SeqNum: []imap.SeqSet{{{Start: 1, Stop: 1}}, {{Start: 2, Stop: 2}}},
	}
	data, err = se.Search(imapserver.NumKindSeq, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := data.AllSeqNums(); len(got) != 0 {
		t.Fatalf("disjoint standalone SeqNum criteria should AND to empty, got %v", got)
	}

	criteria = &imap.SearchCriteria{
		SeqNum: []imap.SeqSet{{{Start: 1, Stop: 1}, {Start: 2, Stop: 2}}},
		UID:    []imap.UIDSet{{{Start: imap.UID(1), Stop: imap.UID(42)}, {Start: imap.UID(0), Stop: 0}}},
	}
	data, err = se.Search(imapserver.NumKindUID, criteria, nil)
	if err != nil {
		t.Fatal(err)
	}
	got = data.AllUIDs()
	if len(got) != 2 || got[0] != imap.UID(1) || got[1] != imap.UID(42) {
		t.Fatalf("multi-range set within one key should OR ranges, got UIDs %v", got)
	}
}

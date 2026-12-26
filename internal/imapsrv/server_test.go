package imapsrv

import (
	"reflect"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestResolveSeqRanges(t *testing.T) {
	cases := []struct {
		name string
		set  imap.SeqSet
		max  uint32
		want []store.MessageRange
	}{
		{
			name: "reversed and merged",
			set:  imap.SeqSet{{Start: 5, Stop: 2}, {Start: 6, Stop: 8}, {Start: 1, Stop: 2}},
			want: []store.MessageRange{{Start: 1, Stop: 8}},
		},
		{
			name: "star resolves to max",
			set:  imap.SeqSet{{Start: 3, Stop: 0}},
			max:  10,
			want: []store.MessageRange{{Start: 3, Stop: 10}},
		},
		{
			name: "clamped to folder count",
			set:  imap.SeqSet{{Start: 1, Stop: 2}, {Start: 8, Stop: 20}},
			max:  10,
			want: []store.MessageRange{{Start: 1, Stop: 2}, {Start: 8, Stop: 10}},
		},
		{
			name: "empty folder",
			set:  imap.SeqSet{{Start: 0, Stop: 0}},
			max:  0,
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveSeqRanges(tc.set, tc.max)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("resolveSeqRanges = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestResolveUIDRanges(t *testing.T) {
	set := imap.UIDSet{
		{Start: imap.UID(9), Stop: imap.UID(20)},
		{Start: imap.UID(0), Stop: imap.UID(0)},
	}
	got := resolveUIDRanges(set, 15)
	want := []store.MessageRange{{Start: 9, Stop: 15}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolveUIDRanges = %v, want %v", got, want)
	}
}

func TestExpungedSeqNumbers(t *testing.T) {
	got := expungedSeqNumbers([]int64{10, 12, 15, 20}, []int64{10, 15, 25})
	want := []uint32{2, 4}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expungedSeqNumbers = %v, want %v", got, want)
	}
	if !hasNewMessageID([]int64{10, 12, 15, 20}, []int64{10, 15, 25}) {
		t.Fatal("new message ID was not detected")
	}
	if hasNewMessageID([]int64{10, 15}, []int64{10, 15}) {
		t.Fatal("unchanged IDs were reported as new")
	}
}

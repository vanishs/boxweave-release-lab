package install

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	incus "github.com/lxc/incus/v7/client"

	"github.com/lxc/incus/v7/shared/api"
	"github.com/vanishs/boxweave/internal/state"
)

func TestPR211DiscardLeaseExactUnbootedEUI64(t *testing.T) {
	b := state.VerifiedCreateBinding{MAC: "02:16:3e:11:22:33", IPv4: "10.42.85.12", IPv6: "fd42:4c5e:23f8:e443:16:3eff:fe11:2233"}
	for _, tc := range []struct {
		label         string
		lease         api.NetworkLease
		present, want bool
	}{
		{"static v4", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv4, Type: "static"}, true, true},
		{"static v6", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv6, Type: "static"}, true, true},
		{"Incus synthetic EUI64", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv6, Type: "dynamic"}, true, true},
		{"dynamic v4", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv4, Type: "dynamic"}, true, false},
		{"foreign hostname", api.NetworkLease{Hostname: "foreign", Hwaddr: b.MAC, Address: b.IPv6, Type: "dynamic"}, true, false},
		{"foreign MAC", api.NetworkLease{Hostname: "pending", Hwaddr: "02:16:3e:11:22:44", Address: b.IPv6, Type: "dynamic"}, true, false},
		{"missing MAC", api.NetworkLease{Hostname: "pending", Address: b.IPv6, Type: "dynamic"}, true, false},
		{"foreign address", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: "fd42:4c5e:23f8:e443::99", Type: "dynamic"}, true, false},
		{"absent static", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv4, Type: "static"}, false, false},
		{"absent dynamic", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv6, Type: "dynamic"}, false, false},
		{"unexpected type", api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv6, Type: "gateway"}, true, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if got := discardLeaseOwned(tc.lease, "pending", b, tc.present); got != tc.want {
				t.Fatalf("got %t want %t", got, tc.want)
			}
		})
	}
	b.IPv6 = "fd42:4c5e:23f8:e443::99"
	if discardLeaseOwned(api.NetworkLease{Hostname: "pending", Hwaddr: b.MAC, Address: b.IPv6, Type: "dynamic"}, "pending", b, true) {
		t.Fatal("non-EUI64 dynamic address accepted")
	}
}

type pr211DiscardUnitClient struct {
	incus.InstanceServer
	calls   int
	present bool
}
type pr211DiscardUnitOperation struct {
	incus.Operation
}

func (pr211DiscardUnitOperation) Get() api.Operation {
	return api.Operation{ID: "fixture-native-delete"}
}
func (pr211DiscardUnitOperation) Wait() error { return nil }
func (c *pr211DiscardUnitClient) DeleteInstance(name string) (incus.Operation, error) {
	if name != "fixture-only" || !c.present {
		return nil, errors.New("unexpected fixture delete")
	}
	c.calls++
	c.present = false
	return pr211DiscardUnitOperation{}, nil
}

func TestPR211DiscardVerifiedSettlementResume(t *testing.T) {
	j := discardCreateJournal{Project: "user-1001", Bridge: "incusbr-1001", OriginalID: "fixture-create", Name: "fixture-only", NativePresence: "PRESENT", NativeSHA256: "before", OriginalSHA256: "original", NativeID: "original-native", UUID: "fixture-uuid", ReviewSHA256: "review"}
	client := &pr211DiscardUnitClient{present: true}
	// Only a private in-memory journal and fake SDK client. The installed
	// authority and native postcondition are covered separately by N2.
	journal := map[string][]byte{}
	read := func(stage string, v any) error {
		raw, ok := journal[stage]
		if !ok {
			return os.ErrNotExist
		}
		return json.Unmarshal(raw, v)
	}
	write := func(stage string, v any) error {
		if _, ok := journal[stage]; ok {
			return os.ErrExist
		}
		raw, e := json.Marshal(v)
		if e == nil {
			journal[stage] = raw
		}
		return e
	}
	check := func() (discardCreateEvidence, error) {
		presence, digest := "ABSENT", "after"
		if client.present {
			presence, digest = "PRESENT", "before"
		}
		return discardCreateEvidence{review: DiscardCreateReview{NativePresence: presence}, nativeSHA: digest, client: client}, nil
	}
	allowed := func() error { return nil }
	failure := errors.New("fixture settlement unavailable")
	var proof state.DiscardCreateProof
	calls := 0
	settle := func(p state.DiscardCreateProof) (state.RecoveryRecord, error) {
		calls++
		if client.present || !p.AbsenceVerified || journal["verified"] == nil {
			t.Fatal("settlement before durable absence witness")
		}
		if calls == 1 {
			proof = p
			return state.RecoveryRecord{}, failure
		}
		if p != proof {
			t.Fatal("resumed proof differs from original")
		}
		return state.RecoveryRecord{OriginalID: p.OriginalID, Disposition: "DISCARDED"}, nil
	}
	if _, e := completeReviewedDiscard(j, check, allowed, allowed, read, write, settle); !errors.Is(e, failure) {
		t.Fatal("settlement failure lost", e)
	}
	if client.calls != 1 || len(journal) != 3 || journal["delete-dispatch"] == nil || journal["delete-native"] == nil {
		t.Fatal("incorrect journal boundary", client.calls, journal)
	}
	before := map[string][]byte{}
	for k, v := range journal {
		before[k] = append([]byte(nil), v...)
	}
	// An independently observed present instance after the dispatch is
	// never eligible for another native deletion, even with the same key.
	client.present = true
	if _, e := completeReviewedDiscard(j, check, allowed, allowed, read, write, settle); e == nil {
		t.Fatal("present instance after verified delete was accepted")
	}
	client.present = false
	got, e := completeReviewedDiscard(j, check, allowed, allowed, read, write, settle)
	if e != nil || got.Disposition != "DISCARDED" || got.OriginalID != j.OriginalID || client.calls != 1 || calls != 2 || !reflect.DeepEqual(journal, before) {
		t.Fatal(got, e, client.calls, calls)
	}
	// A changed absence witness is not a valid basis for settlement.
	changed := func() (discardCreateEvidence, error) {
		o, e := check()
		o.nativeSHA = "changed"
		return o, e
	}
	if _, e = completeReviewedDiscard(j, changed, allowed, allowed, read, write, settle); e == nil || calls != 2 {
		t.Fatal("changed witness accepted", e)
	}
}

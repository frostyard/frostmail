package compose

import (
	"reflect"
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestFromOptions(t *testing.T) {
	work := api.Account{ID: 1, Kind: api.AccountKindIMAP, Email: "ann@work.test"}
	gmail := api.Account{ID: 2, Kind: api.AccountKindGmail, Email: "ann@gmail.com"}
	archive := api.Account{ID: 3, Kind: api.AccountKindIMAP, Email: "ann@old.test", ReadOnly: true}
	gmailIMAP := api.Account{ID: 4, Kind: api.AccountKindIMAP, Email: "ann@gmail.com"}
	identities := []api.Identity{
		{ID: 20, AccountID: 2, Email: "ann@gmail.com"},
		{ID: 10, AccountID: 1, Email: "ann@work.test"},
		{ID: 11, AccountID: 1, Email: "sales@work.test"},
		{ID: 30, AccountID: 3, Email: "ann@old.test"},
		{ID: 40, AccountID: 4, Email: "ANN@gmail.com"},
		{ID: 90, AccountID: 9, Email: "ann@gone.test"},
	}
	tests := []struct {
		name     string
		accounts []api.Account
		current  int64
		want     []FromOption
	}{
		{"every writable account, in the accounts' order", []api.Account{work, gmail, archive}, 10, []FromOption{
			{10, 1, "ann@work.test"}, {11, 1, "sales@work.test"}, {20, 2, "ann@gmail.com"},
		}},
		{"the draft's identity in a read-only account", []api.Account{work, archive}, 30, []FromOption{
			{10, 1, "ann@work.test"}, {11, 1, "sales@work.test"}, {30, 3, "ann@old.test"},
		}},
		{"the draft's identity in no listed account", []api.Account{work}, 90, []FromOption{
			{10, 1, "ann@work.test"}, {11, 1, "sales@work.test"}, {90, 9, "ann@gone.test"},
		}},
		{"the same address in 2 accounts", []api.Account{gmail, gmailIMAP}, 20, []FromOption{
			{20, 2, "ann@gmail.com (gmail · ann@gmail.com)"}, {40, 4, "ANN@gmail.com (imap · ann@gmail.com)"},
		}},
		{"no account yet", nil, 10, []FromOption{{10, 1, "ann@work.test"}}},
		{"no identity yet", []api.Account{work}, 0, []FromOption{{10, 1, "ann@work.test"}, {11, 1, "sales@work.test"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FromOptions(tt.accounts, identities, tt.current)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FromOptions = %v\nwant %v", got, tt.want)
			}
		})
	}
	if got := FromOptions(nil, nil, 10); len(got) != 0 {
		t.Errorf("FromOptions with no identities = %v, want none", got)
	}
}

package compose

import (
	"slices"
	"strings"

	"github.com/frostyard/frostmail/api"
)

// FromOption is 1 entry of the compose window's From menu.
type FromOption struct {
	IdentityID int64
	AccountID  int64
	Label      string
}

// FromOptions lists the identities a draft can be sent from (ADR-0065):
// those of every account that is not read-only, in the order of accounts,
// each in the order of identities. The draft's own identity, current, is
// listed even when its account is read-only or not in accounts, so the
// menu always shows it. Each label is the identity's address; when 2
// listed identities have the same address (without case), each adds its
// account's kind and address in parentheses.
func FromOptions(accounts []api.Account, identities []api.Identity, current int64) []FromOption {
	byAccount := map[int64]api.Account{}
	for _, a := range accounts {
		byAccount[a.ID] = a
	}
	var listed []api.Identity
	for _, a := range accounts {
		for _, i := range identities {
			if i.AccountID == a.ID && (!a.ReadOnly || i.ID == current) {
				listed = append(listed, i)
			}
		}
	}
	if !slices.ContainsFunc(listed, func(i api.Identity) bool { return i.ID == current }) {
		if at := slices.IndexFunc(identities, func(i api.Identity) bool { return i.ID == current }); at >= 0 {
			listed = append(listed, identities[at])
		}
	}
	count := map[string]int{}
	for _, i := range listed {
		count[strings.ToLower(i.Email)]++
	}
	out := make([]FromOption, 0, len(listed))
	for _, i := range listed {
		label := i.Email
		if count[strings.ToLower(i.Email)] > 1 {
			if a, ok := byAccount[i.AccountID]; ok {
				label += " (" + string(a.Kind) + " · " + a.Email + ")"
			}
		}
		out = append(out, FromOption{IdentityID: i.ID, AccountID: i.AccountID, Label: label})
	}
	return out
}

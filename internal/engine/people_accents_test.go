package engine_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/frostyard/frostmail/internal/vcardx"
)

func TestPeopleListAccents(t *testing.T) {
	ctx := t.Context()
	srv := rpctest.Start(t)
	client := srv.Dial(t)
	account, err := client.Account().Create(ctx, createParams("me@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}

	// Seed sort keys in the existing on-disk format, with accents intact.
	// Insert West first to make the assertion independent of object ID order.
	var alvarez, avila, west, numeric, greek api.PersonSummary
	err = srv.DB.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.SetService(ctx, account.ID, api.ServiceKindContacts, true, "https://dav.test/"); err != nil {
			return err
		}
		books, err := tx.ReplaceCollections(ctx, account.ID, api.CollectionKindAddressbook, []store.RemoteCollection{
			{Href: "/ab/", Name: "Contacts"},
		})
		if err != nil {
			return err
		}
		for i, contact := range []struct {
			name, key, index string
			want             *api.PersonSummary
		}{
			{"Zoe West", "west zoe", "W", &west},
			{"Sofía Álvarez", "álvarez sofía", "A", &alvarez},
			{"A\u0301lvaro A\u0301vila", "a\u0301vila a\u0301lvaro", "A", &avila},
			{"3M", "3m", "#", &numeric},
			{"Δέλτα", "δέλτα", "#", &greek},
		} {
			uid := fmt.Sprintf("contact-%d", i)
			id, err := tx.PutObject(ctx, store.Object{CollectionID: books[0].ID, Href: "/ab/" + uid + ".vcf",
				Kind: store.ObjectVCard, Raw: vcardx.New(uid, contact.name, "")})
			if err != nil {
				return err
			}
			if err := tx.IndexContact(ctx, id, store.ContactIndex{DisplayName: contact.name, SortKey: contact.key}); err != nil {
				return err
			}
			*contact.want = api.PersonSummary{ID: id, DisplayName: contact.name, Index: contact.index}
		}
		return tx.RelinkPeople(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}

	scoped, _ := srv.DialAs(t, api.Caller{Kind: api.CallerKindAgent, Token: "t", Scope: api.Scope{Accounts: []int64{account.ID}}})
	for _, tc := range []struct {
		name   string
		client *api.Client
	}{
		{"desktop", client}, {"scoped", scoped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, query := range []struct {
				text string
				want []api.PersonSummary
			}{
				{"", []api.PersonSummary{alvarez, avila, west, numeric, greek}},
				{"alvarez", []api.PersonSummary{alvarez}},
				{"A\u0301LVAREZ sofi", []api.PersonSummary{alvarez}},
				{"avila", []api.PersonSummary{avila}},
				{"alvarez missing", nil},
			} {
				got, err := tc.client.People().List(ctx, &api.PeopleListParams{Query: &query.text})
				if err != nil || !slices.Equal(got, query.want) {
					t.Errorf("people.list %q = %+v, %v; want %+v", query.text, got, err, query.want)
				}
			}
		})
	}
}

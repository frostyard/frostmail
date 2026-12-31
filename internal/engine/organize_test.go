package engine_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

// TestViewConditions: view.open narrows by conditions (ADR-0023), and
// refuses ones it cannot compile and smart mailboxes that do not exist.
func TestViewConditions(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ids := conversation(t, srv, c)
	ctx := t.Context()
	archive := api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
		{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "archive"}}}
	v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Conditions: &archive}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: 10})
	if err != nil || !slices.Equal(summaryIDs(rows), []int64{ids[3]}) {
		t.Errorf("role is archive = %v, %v; want [%d]", summaryIDs(rows), err, ids[3])
	}
	bad := api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
		{Field: api.ConditionFieldUnread, Op: api.ConditionOpIs, Value: "yes"}}}
	if _, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{Conditions: &bad}}); code(err) != api.CodeInvalidParams {
		t.Errorf("unread is yes: %v, want invalidParams", err)
	}
	if _, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{SmartMailboxID: ptr(int64(1))}}); code(err) != api.CodeNotFound {
		t.Errorf("an unknown smartMailboxId: %v, want notFound", err)
	}
}

// TestViewCount: view.count counts each query's messages and unread ones,
// in order, without opening views.
func TestViewCount(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ids := conversation(t, srv, c)
	ctx := t.Context()
	archive := api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
		{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "archive"}}}
	got, err := c.View().Count(ctx, &api.ViewCountParams{Queries: []api.ViewQuery{{Conditions: &archive}, {}, {Threads: ptr(true)}}})
	n := int64(len(ids))
	want := []api.ViewCount{{Total: 1, Unread: 1}, {Total: n, Unread: n}, {Total: n, Unread: n}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("view.count = %+v, %v; want %+v", got, err, want)
	}
	many := make([]api.ViewQuery, 101)
	if _, err := c.View().Count(ctx, &api.ViewCountParams{Queries: many}); code(err) != api.CodeInvalidParams {
		t.Errorf("101 queries: %v, want invalidParams", err)
	}
}

// TestSettings: defaults, changes to the fields given, and refusals
// (docs/design/organize.md, Settings).
func TestSettings(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ctx := t.Context()
	s, err := c.Settings().Get(ctx, &api.SettingsGetParams{})
	if err != nil || s.UndoDelay != 10 || s.NotifyScope != api.NotifyScopeInbox || len(s.FlagNames) != 7 || s.NotifySmartID != nil {
		t.Fatalf("defaults = %+v, %v", s, err)
	}
	names := []string{" Urgent ", "", "", "", "", "", "Someday"}
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{UndoDelay: ptr(int64(30)), FlagNames: names})
	if err != nil || s.UndoDelay != 30 || s.FlagNames[0] != "Urgent" || s.FlagNames[6] != "Someday" || s.NotifyScope != api.NotifyScopeInbox {
		t.Fatalf("set = %+v, %v", s, err)
	}
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{NotifyScope: ptr(api.NotifyScopeVips)})
	if err != nil || s.NotifyScope != api.NotifyScopeVips || s.UndoDelay != 30 || s.FlagNames[0] != "Urgent" {
		t.Fatalf("scope = %+v, %v; want the other settings kept", s, err)
	}
	if got, _ := c.Settings().Get(ctx, &api.SettingsGetParams{}); got == nil || got.NotifyScope != api.NotifyScopeVips || got.UndoDelay != 30 {
		t.Errorf("get after set = %+v", got)
	}
	for name, p := range map[string]*api.SettingsSetParams{
		"undoDelay 15":        {UndoDelay: ptr(int64(15))},
		"unknown scope":       {NotifyScope: ptr(api.NotifyScope("nope"))},
		"six names":           {FlagNames: names[:6]},
		"a long name":         {FlagNames: append([]string{strings.Repeat("x", 41)}, names[1:]...)},
		"smart id, not smart": {NotifySmartID: ptr(int64(1))},
	} {
		if _, err := c.Settings().Set(ctx, p); code(err) != api.CodeInvalidParams {
			t.Errorf("%s: %v, want invalidParams", name, err)
		}
	}
	if _, err := c.Settings().Set(ctx, &api.SettingsSetParams{NotifyScope: ptr(api.NotifyScopeSmart), NotifySmartID: ptr(int64(1))}); code(err) != api.CodeNotFound {
		t.Errorf("the scope of an unknown smart mailbox: %v, want notFound", err)
	}
	if _, err := c.Settings().Set(ctx, &api.SettingsSetParams{NotifyScope: ptr(api.NotifyScopeSmart)}); code(err) != api.CodeInvalidParams {
		t.Errorf("smart scope without a smart mailbox: %v, want invalidParams", err)
	}
}

// TestVIPs: addresses and a person's addresses become VIPs, named from
// People, and stop being VIPs.
func TestVIPs(t *testing.T) {
	ps := newPeopleServer(t)
	ctx := t.Context()
	people, err := ps.c.People().List(ctx, &api.PeopleListParams{})
	if err != nil || len(people) != 1 {
		t.Fatalf("people = %+v, %v", people, err)
	}
	ada := people[0].ID
	got, err := ps.c.Vip().Add(ctx, &api.VipAddParams{Addresses: []string{" Stranger@Example.com "}, PersonID: &ada})
	if err != nil || len(got) != 2 {
		t.Fatalf("vip.add = %+v, %v", got, err)
	}
	if got[0].Address != "ada@example.com" || got[0].Name != "Ada Lovelace" || got[0].PersonID == nil || *got[0].PersonID != ada {
		t.Errorf("ada = %+v", got[0])
	}
	if got[1].Address != "stranger@example.com" || got[1].Name != "Stranger Danger" || got[1].PersonID != nil {
		t.Errorf("stranger = %+v", got[1])
	}
	if again, _ := ps.c.Vip().Add(ctx, &api.VipAddParams{Addresses: []string{"ada@example.com"}}); len(again) != 2 {
		t.Errorf("adding a VIP again = %+v", again)
	}
	if err := ps.c.Vip().Remove(ctx, &api.VipRemoveParams{PersonID: &ada}); err != nil {
		t.Fatal(err)
	}
	if left, _ := ps.c.Vip().List(ctx, &api.VipListParams{}); len(left) != 1 || left[0].Address != "stranger@example.com" {
		t.Errorf("after removing Ada = %+v", left)
	}
	if _, err := ps.c.Vip().Add(ctx, &api.VipAddParams{}); code(err) != api.CodeInvalidParams {
		t.Errorf("nothing to add: %v", err)
	}
	if _, err := ps.c.Vip().Add(ctx, &api.VipAddParams{Addresses: []string{"not an address"}}); code(err) != api.CodeInvalidParams {
		t.Errorf("not an address: %v", err)
	}
	if _, err := ps.c.Vip().Add(ctx, &api.VipAddParams{PersonID: ptr(int64(9999))}); code(err) != api.CodeNotFound {
		t.Errorf("unknown person: %v", err)
	}
}

// TestSmartMailboxes: smart.* keeps smart mailboxes in order with their
// unread counts; a view of one follows its edits; fromSearch saves what a
// search lists; the notification scope can name one.
func TestSmartMailboxes(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	ids := conversation(t, srv, c)
	ctx := t.Context()
	role := func(r string) api.Conditions {
		return api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
			{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: r}}}
	}
	archive, err := c.Smart().Create(ctx, &api.SmartCreateParams{Name: " Archived ", Conditions: role("archive")})
	if err != nil || archive.Name != "Archived" || archive.Position != 0 || archive.Unread != 1 {
		t.Fatalf("create = %+v, %v", archive, err)
	}
	inbox, err := c.Smart().Create(ctx, &api.SmartCreateParams{Name: "In", Conditions: role("inbox"), IncludeTrash: ptr(true)})
	if err != nil || inbox.Position != 1 || !inbox.IncludeTrash || inbox.Unread != 3 {
		t.Fatalf("second = %+v, %v", inbox, err)
	}
	for name, p := range map[string]*api.SmartCreateParams{
		"no name":        {Name: "  ", Conditions: role("inbox")},
		"bad conditions": {Name: "X", Conditions: role("nowhere")},
	} {
		if _, err := c.Smart().Create(ctx, p); code(err) != api.CodeInvalidParams {
			t.Errorf("%s: %v, want invalidParams", name, err)
		}
	}

	v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{SmartMailboxID: &archive.ID}})
	if err != nil || v.Count != 1 {
		t.Fatalf("view of Archived = %+v, %v", v, err)
	}
	if _, err := c.Smart().Update(ctx, &api.SmartUpdateParams{ID: archive.ID, Conditions: ptr(role("inbox"))}); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(5 * time.Second)
	for delta := false; !delta; {
		select {
		case env := <-c.Notifications():
			ev, err := api.DecodeEvent(env.Event, env.Data)
			d, ok := ev.(api.ViewDelta)
			delta = err == nil && ok && d.ID == v.ID
		case <-timeout:
			t.Fatal("no view.delta after the edit")
		}
	}
	rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: 10})
	if err != nil || !slices.Equal(summaryIDs(rows), []int64{ids[2], ids[1], ids[0]}) {
		t.Fatalf("the view did not follow the edit: %v, %v", summaryIDs(rows), err)
	}
	counts, err := c.View().Count(ctx, &api.ViewCountParams{Queries: []api.ViewQuery{{SmartMailboxID: &inbox.ID}}})
	if err != nil || len(counts) != 1 || counts[0].Total != 3 {
		t.Errorf("count = %+v, %v", counts, err)
	}
	if _, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{SmartMailboxID: ptr(int64(9999))}}); code(err) != api.CodeNotFound {
		t.Errorf("unknown smart mailbox: %v", err)
	}

	if err := c.Smart().Move(ctx, &api.SmartMoveParams{ID: inbox.ID, Position: 0}); err != nil {
		t.Fatal(err)
	}
	list, err := c.Smart().List(ctx, &api.SmartListParams{})
	if err != nil || len(list) != 2 || list[0].ID != inbox.ID || list[1].ID != archive.ID {
		t.Errorf("after the move = %+v, %v", list, err)
	}

	cond, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "plan is:unread"})
	want := []api.Condition{
		{Field: api.ConditionFieldContent, Op: api.ConditionOpContains, Value: "plan"},
		{Field: api.ConditionFieldUnread, Op: api.ConditionOpIs, Value: "true"},
	}
	if err != nil || cond.Match != api.ConditionMatchAll || !slices.Equal(cond.Conditions, want) {
		t.Errorf("fromSearch = %+v, %v", cond, err)
	}

	inboxCond, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "is:unread", Role: ptr(api.MailboxRoleInbox)})
	wantInbox := []api.Condition{
		{Field: api.ConditionFieldUnread, Op: api.ConditionOpIs, Value: "true"},
		{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "inbox"},
	}
	if err != nil || !slices.Equal(inboxCond.Conditions, wantInbox) {
		t.Errorf("All Inboxes fromSearch = %+v, %v", inboxCond, err)
	}
	sentCond, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "Plan", Role: ptr(api.MailboxRoleSent)})
	wantSent := []api.Condition{
		{Field: api.ConditionFieldContent, Op: api.ConditionOpContains, Value: "Plan"},
		{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "sent"},
	}
	if err != nil || !slices.Equal(sentCond.Conditions, wantSent) {
		t.Errorf("Sent fromSearch = %+v, %v", sentCond, err)
	}

	inboxSmart, err := c.Smart().Create(ctx, &api.SmartCreateParams{
		Name: "Inbox Plan", Conditions: *inboxCond, IncludeTrash: ptr(true), IncludeSent: ptr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		v, err := c.View().Open(ctx, &api.ViewOpenParams{Query: api.ViewQuery{SmartMailboxID: &inboxSmart.ID}})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := c.View().Range(ctx, &api.ViewRangeParams{ID: v.ID, Start: 0, End: 10})
		if err != nil || !slices.Equal(summaryIDs(rows), []int64{ids[2], ids[1], ids[0]}) {
			t.Errorf("saved All Inboxes attempt %d = %v, %v; want inbox-only [%d %d %d] (not archived [%d])",
				attempt+1, summaryIDs(rows), err, ids[2], ids[1], ids[0], ids[3])
		}
	}

	roleText, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "in:archive", Role: ptr(api.MailboxRoleInbox)})
	wantRoleText := []api.Condition{
		{Field: api.ConditionFieldRole, Op: api.ConditionOpAnyof, Value: "archive"},
		{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "inbox"},
	}
	if err != nil || !slices.Equal(roleText.Conditions, wantRoleText) {
		t.Errorf("role-named text fromSearch = %+v, %v", roleText, err)
	}

	mbs, err := srv.DB.ListMailboxes(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var inboxID int64
	for _, mb := range mbs {
		if mb.Role == api.MailboxRoleInbox {
			inboxID = mb.ID
		}
	}
	mailboxText, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "in:archive", MailboxID: ptr(inboxID)})
	wantMailboxText := []api.Condition{
		{Field: api.ConditionFieldRole, Op: api.ConditionOpAnyof, Value: "archive"},
		{Field: api.ConditionFieldMailbox, Op: api.ConditionOpIs, Value: strconv.FormatInt(inboxID, 10)},
	}
	if err != nil || !slices.Equal(mailboxText.Conditions, wantMailboxText) {
		t.Errorf("mailbox-and-role text fromSearch = %+v, %v", mailboxText, err)
	}

	if _, err := c.Smart().FromSearch(ctx, &api.SmartFromSearchParams{Text: "x", MailboxID: ptr(int64(9999))}); code(err) != api.CodeNotFound {
		t.Errorf("fromSearch in an unknown mailbox: %v", err)
	}

	s, err := c.Settings().Set(ctx, &api.SettingsSetParams{NotifyScope: ptr(api.NotifyScopeSmart), NotifySmartID: &archive.ID})
	if err != nil || s.NotifyScope != api.NotifyScopeSmart || s.NotifySmartID == nil || *s.NotifySmartID != archive.ID {
		t.Fatalf("smart scope = %+v, %v", s, err)
	}
	if _, err := c.Settings().Set(ctx, &api.SettingsSetParams{NotifySmartID: ptr(int64(9999))}); code(err) != api.CodeNotFound {
		t.Errorf("scope of an unknown smart mailbox: %v", err)
	}
	if err := c.Smart().Delete(ctx, &api.SmartDeleteParams{ID: archive.ID}); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.Settings().Get(ctx, &api.SettingsGetParams{}); s == nil || s.NotifyScope != api.NotifyScopeInbox {
		t.Errorf("after deleting the scope's smart mailbox = %+v", s)
	}
}

func TestRules(t *testing.T) {
	srv := rpctest.Start(t)
	c := srv.Dial(t)
	conversation(t, srv, c)
	ctx := t.Context()
	mbs, err := srv.DB.ListMailboxes(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var inbox, archive store.Mailbox
	for _, mb := range mbs {
		switch mb.Path {
		case "INBOX":
			inbox = mb
		case "Archive":
			archive = mb
		}
	}
	from := api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
		{Field: api.ConditionFieldFrom, Op: api.ConditionOpContains, Value: "ann"}}}
	move := api.RuleAction{Kind: api.RuleActionKindMove, MailboxID: &archive.ID}
	read := api.RuleAction{Kind: api.RuleActionKindRead}

	ann, err := c.Rule().Create(ctx, &api.RuleCreateParams{Name: " Ann ", Conditions: from, Actions: []api.RuleAction{read, move}})
	if err != nil || ann.Name != "Ann" || ann.Position != 0 || !ann.Enabled || ann.Problem != nil || len(ann.Actions) != 2 {
		t.Fatalf("create = %+v, %v", ann, err)
	}
	off, err := c.Rule().Create(ctx, &api.RuleCreateParams{Name: "Off", Conditions: from, Actions: []api.RuleAction{read}, Enabled: ptr(false)})
	if err != nil || off.Position != 1 || off.Enabled {
		t.Fatalf("second = %+v, %v", off, err)
	}
	for name, want := range map[string]struct {
		p    api.RuleCreateParams
		code api.ErrorCode
	}{
		"no name":         {api.RuleCreateParams{Name: " ", Conditions: from, Actions: []api.RuleAction{read}}, api.CodeInvalidParams},
		"bad conditions":  {api.RuleCreateParams{Name: "X", Conditions: api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{{Field: api.ConditionFieldRole, Op: api.ConditionOpIs, Value: "nowhere"}}}, Actions: []api.RuleAction{read}}, api.CodeInvalidParams},
		"no actions":      {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{}}, api.CodeInvalidParams},
		"unknown kind":    {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: "forward"}}}, api.CodeInvalidParams},
		"move nowhere":    {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindMove}}}, api.CodeInvalidParams},
		"unknown mailbox": {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindCopy, MailboxID: ptr(int64(9999))}}}, api.CodeNotFound},
		"read a mailbox":  {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindRead, MailboxID: &inbox.ID}}}, api.CodeInvalidParams},
		"flag no color":   {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindFlag}}}, api.CodeInvalidParams},
		"flag color 8":    {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindFlag, Color: ptr(int64(8))}}}, api.CodeInvalidParams},
		"stop a color":    {api.RuleCreateParams{Name: "X", Conditions: from, Actions: []api.RuleAction{{Kind: api.RuleActionKindStop, Color: ptr(int64(1))}}}, api.CodeInvalidParams},
	} {
		if _, err := c.Rule().Create(ctx, &want.p); code(err) != want.code {
			t.Errorf("%s: %v, want %s", name, err, want.code)
		}
	}

	if err := c.Rule().Move(ctx, &api.RuleMoveParams{ID: off.ID, Position: 0}); err != nil {
		t.Fatal(err)
	}
	list, err := c.Rule().List(ctx, &api.RuleListParams{})
	if err != nil || len(list) != 2 || list[0].ID != off.ID || list[1].ID != ann.ID || list[1].Position != 1 {
		t.Errorf("after the move = %+v, %v", list, err)
	}
	if err := c.Rule().Move(ctx, &api.RuleMoveParams{ID: off.ID, Position: -1}); code(err) != api.CodeInvalidParams {
		t.Errorf("a negative position: %v", err)
	}

	// The Archive mailbox goes: the rule says so, and can still be renamed
	// and turned off, but not given actions that name it.
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.ReplaceMailboxes(ctx, inbox.AccountID, []store.ServerMailbox{{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := c.Rule().Update(ctx, &api.RuleUpdateParams{ID: ann.ID, Name: ptr("Ann's"), Enabled: ptr(false)})
	if err != nil || got.Name != "Ann's" || got.Enabled || got.Problem == nil || !strings.Contains(*got.Problem, "action 2") {
		t.Errorf("update of a rule whose mailbox is gone = %+v, %v", got, err)
	}
	if _, err := c.Rule().Update(ctx, &api.RuleUpdateParams{ID: ann.ID, Actions: []api.RuleAction{move}}); code(err) != api.CodeNotFound {
		t.Errorf("actions naming a gone mailbox: %v", err)
	}
	if got, err := c.Rule().Update(ctx, &api.RuleUpdateParams{ID: ann.ID, Actions: []api.RuleAction{read}}); err != nil || got.Problem != nil {
		t.Errorf("fixed actions = %+v, %v", got, err)
	}
	if _, err := c.Rule().Update(ctx, &api.RuleUpdateParams{ID: 9999, Enabled: ptr(true)}); code(err) != api.CodeNotFound {
		t.Errorf("update of an unknown rule: %v", err)
	}

	if err := c.Rule().Delete(ctx, &api.RuleDeleteParams{ID: off.ID}); err != nil {
		t.Fatal(err)
	}
	if list, _ := c.Rule().List(ctx, &api.RuleListParams{}); len(list) != 1 || list[0].ID != ann.ID || list[0].Position != 0 {
		t.Errorf("after the delete = %+v", list)
	}
	if err := c.Rule().Delete(ctx, &api.RuleDeleteParams{ID: off.ID}); code(err) != api.CodeNotFound {
		t.Errorf("delete twice: %v", err)
	}
	// Without sync, nothing can apply rules.
	if _, err := c.Rule().Apply(ctx, &api.RuleApplyParams{IDs: []int64{1}}); code(err) != api.CodeUnavailable {
		t.Errorf("apply without sync: %v", err)
	}
}

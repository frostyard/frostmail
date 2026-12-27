package mailsync

import (
	"slices"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

// TestGmailRulesMoveToALabel: on Gmail a rule's move takes new mail out of
// the inbox into a label, as label edits; mail of the first sync and mail
// that matched no rule stay; nothing runs twice.
func TestGmailRulesMoveToALabel(t *testing.T) {
	e := newGmailEnv(t)
	g := e.g
	ctx := t.Context()
	g.add(gAll, "Old invoice", 0, `\Inbox`)
	e.pass()
	work := e.mbs["Work"]
	if err := e.db.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.CreateRule(ctx, store.Rule{Name: "Invoices", Enabled: true,
			Conditions: api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
				{Field: api.ConditionFieldSubject, Op: api.ConditionOpContains, Value: "invoice"}}},
			Actions: []api.RuleAction{{Kind: api.RuleActionKindMove, MailboxID: &work}, {Kind: api.RuleActionKindRead}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.a.runRules(ctx)
	eq(t, "INBOX after the first sync's rules", e.subjects("INBOX"), []string{"Old invoice"})

	g.add(gAll, "Invoice 7", 0, `\Inbox`)
	g.add(gAll, "Hello", 0, `\Inbox`)
	e.pass()
	e.a.runRules(ctx)
	eq(t, "INBOX", e.subjects("INBOX"), []string{"Hello", "Old invoice"})
	eq(t, "Work", e.subjects("Work"), []string{"Invoice 7"})
	if waiting, _ := e.db.RulesWaiting(ctx, e.a.acct.ID); len(waiting) != 0 {
		t.Errorf("still waiting: %v", waiting)
	}
	e.replay()
	eq(t, "Invoice 7's labels", sorted(g.find("Invoice 7").labels), []string{"Work"})
	if !slices.Contains(g.find("Invoice 7").flags, `\Seen`) {
		t.Errorf("Invoice 7's flags = %q, want \\Seen", g.find("Invoice 7").flags)
	}
	e.pass()
	e.a.runRules(ctx)
	eq(t, "Work after another pass", e.subjects("Work"), []string{"Invoice 7"})
}

// A rule's flag group without a usable server copy must not discard
// flagging or later actions for the other messages in the same run.
func TestApplyRulesKeepsOtherActionsWhenNoFlagCopyCanBeNamed(t *testing.T) {
	for _, kind := range []api.RuleActionKind{api.RuleActionKindRead, api.RuleActionKindFlag} {
		t.Run(string(kind), func(t *testing.T) {
			e := newGmailEnv(t)
			ctx := t.Context()
			other := e.g.add(gAll, "Other", 0, `\Inbox`)
			receipt := restoreWithoutGmailID(e)
			addRule := func(subject string, actions ...api.RuleAction) {
				e.query(func(tx *store.Tx) error {
					_, err := tx.CreateRule(ctx, store.Rule{Name: subject, Enabled: true,
						Conditions: api.Conditions{Match: api.ConditionMatchAll, Conditions: []api.Condition{
							{Field: api.ConditionFieldSubject, Op: api.ConditionOpIs, Value: subject}}},
						Actions: actions})
					return err
				})
			}
			unavailable := api.RuleAction{Kind: kind}
			if kind == api.RuleActionKindFlag {
				unavailable.Color = new(int64(2)) // after Other's group
			}
			addRule("Receipt", unavailable)
			addRule("Other", api.RuleAction{Kind: api.RuleActionKindFlag, Color: new(int64(1))}, api.RuleAction{Kind: api.RuleActionKindDelete})

			if n, err := e.a.m.ApplyRules(ctx, []int64{receipt, e.id("Other")}); err != nil || n != 2 {
				t.Errorf("ApplyRules = %d, %v; want 2 matches and no error", n, err)
			}
			e.replay()
			if other.folder != gTrash || !slices.Contains(other.flags, `\Flagged`) {
				t.Errorf("Other in %q with flags %q, want flagged in Trash", other.folder, other.flags)
			}
			eq(t, "Receipt's server flags", e.g.find("Receipt").flags, nil)
			e.expectRefusal()
		})
	}
}

package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/frostyard/clix"
	"github.com/frostyard/frostmail/api"
	"github.com/spf13/cobra"
)

func newCalCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{Use: "cal", Short: "Inspect and manage calendars and events"}
	cmd.AddCommand(newCalLsCmd(opts), newCalAgendaCmd(opts), newCalSearchCmd(opts))
	cmd.AddCommand(newCalAddCmd(opts), newCalRmCmd(opts), newCalAddFromMessageCmd(opts))
	return cmd
}

func newCalLsCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use: "ls", Short: "List calendars", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			c, _, err := opts.dial(ctx)
			if err != nil {
				return err
			}
			defer c.Close()
			kind := api.CollectionKindCalendar
			rows, err := c.Account().Collections(ctx, &api.AccountCollectionsParams{Kind: &kind})
			if err != nil {
				return err
			}
			if written, err := clix.OutputJSON(rows); err != nil || written {
				return err
			}
			return printCalendars(cmd.OutOrStdout(), rows)
		},
	}
}

func printCalendars(w io.Writer, rows []api.Collection) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tACCOUNT\tNAME\tSHOWN\tREAD-ONLY")
	for _, row := range rows {
		fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\n", row.ID, row.AccountID, pimCell(row.Name), pimYesNo(row.Enabled), pimYesNo(row.ReadOnly))
	}
	return tw.Flush()
}

func pimYesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func agendaRange(from, zone string, days int) (*api.CalendarRangeParams, *time.Location, error) {
	if days < 1 || days > 400 {
		return nil, nil, fmt.Errorf("days must be between 1 and 400")
	}
	loc := time.Local
	if zone != "" {
		var err error
		if loc, err = time.LoadLocation(zone); err != nil {
			return nil, nil, fmt.Errorf("invalid time zone %q: %w", zone, err)
		}
	}
	if from == "" {
		from = time.Now().In(loc).Format(time.DateOnly)
	}
	start, err := time.ParseInLocation(time.DateOnly, from, loc)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid date %q: %w", from, err)
	}
	p := &api.CalendarRangeParams{From: from, To: start.AddDate(0, 0, days).Format(time.DateOnly)}
	if zone != "" && zone != "Local" {
		p.TimeZone = &zone // else maild reads the days in its own zone
	}
	return p, loc, nil
}

func newCalAgendaCmd(opts *rootOptions) *cobra.Command {
	var from, zone string
	var days int
	var ids bool
	cmd := &cobra.Command{
		Use: "agenda", Short: "Show upcoming events", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, loc, err := agendaRange(from, zone, days)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			c, _, err := opts.dial(ctx)
			if err != nil {
				return err
			}
			defer c.Close()
			rows, err := c.Calendar().Range(ctx, p)
			if err != nil {
				return err
			}
			return outputAgenda(cmd, rows, loc, ids)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "first day (YYYY-MM-DD; default: today)")
	cmd.Flags().IntVar(&days, "days", 7, "number of days")
	cmd.Flags().StringVar(&zone, "zone", "", "time zone (IANA; default: the local zone)")
	cmd.Flags().BoolVar(&ids, "ids", false, "show event and occurrence IDs")
	return cmd
}

func newCalSearchCmd(opts *rootOptions) *cobra.Command {
	var zone string
	var limit int64
	var ids bool
	cmd := &cobra.Command{
		Use: "search <words>...", Short: "Find events by title, location, notes or people", Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			loc := time.Local
			p := &api.CalendarSearchParams{Query: strings.Join(args, " ")}
			if zone != "" && zone != "Local" { // else maild reads today in its own zone
				var err error
				if loc, err = time.LoadLocation(zone); err != nil {
					return fmt.Errorf("invalid time zone %q: %w", zone, err)
				}
				p.TimeZone = &zone
			}
			if cmd.Flags().Changed("limit") {
				p.Limit = &limit
			}
			ctx := cmd.Context()
			c, _, err := opts.dial(ctx)
			if err != nil {
				return err
			}
			defer c.Close()
			rows, err := c.Calendar().Search(ctx, p)
			if err != nil {
				return err
			}
			return outputAgenda(cmd, rows, loc, ids)
		},
	}
	cmd.Flags().StringVar(&zone, "zone", "", "time zone (IANA; default: the local zone)")
	cmd.Flags().Int64Var(&limit, "limit", 0, "at most this many, the nearest to now (default: maild's, 100)")
	cmd.Flags().BoolVar(&ids, "ids", false, "show event and occurrence IDs")
	return cmd
}

func outputAgenda(cmd *cobra.Command, rows []api.Occurrence, loc *time.Location, ids bool) error {
	if written, err := clix.OutputJSON(rows); err != nil || written {
		return err
	}
	return printAgenda(cmd.OutOrStdout(), rows, loc, ids)
}

func printAgenda(w io.Writer, rows []api.Occurrence, loc *time.Location, ids bool) error {
	if len(rows) == 0 {
		_, err := fmt.Fprintln(w, "no events")
		return err
	}
	var b strings.Builder
	seen := make(map[string]bool)
	for _, row := range rows {
		start := row.Start.In(loc)
		if row.AllDay {
			var err error
			start, err = time.ParseInLocation(time.DateOnly, row.StartDate, loc)
			if err != nil {
				return fmt.Errorf("invalid event start date %q: %w", row.StartDate, err)
			}
		}
		day := start.Format(time.DateOnly)
		if !seen[day] {
			fmt.Fprintln(&b, start.Format("2006-01-02 Mon"))
			seen[day] = true
		}
		span := "all day    "
		if !row.AllDay {
			span = start.Format("15:04") + "–" + row.End.In(loc).Format("15:04")
		}
		summary := row.Summary
		if row.Location != "" {
			summary += " (" + row.Location + ")"
		}
		if row.Status == api.EventStatusCancelled {
			summary += " [cancelled]"
		}
		if ids {
			id := fmt.Sprint(row.EventID)
			if row.RecurrenceID != "" {
				id += " " + row.RecurrenceID
			}
			summary += "  [" + id + "]"
		}
		fmt.Fprintf(&b, "  %s  %s\n", span, summary)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func newCalAddFromMessageCmd(opts *rootOptions) *cobra.Command {
	var calendar int64
	cmd := &cobra.Command{
		Use: "add-from-message MESSAGE_ID", Short: "Add the published event in a message to a calendar", Args: cobra.ExactArgs(1),
		Long: "Add the event of a message's text/calendar part that expects no answer (a ticket, a booking)\n" +
			"to the default calendar of the message's account, as the user's own event: without its\n" +
			"organizer, its attendees and its alarms.",
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil || id <= 0 {
				return fmt.Errorf("invalid message ID %q", args[0])
			}
			p := &api.CalendarAddFromMessageParams{MessageID: id}
			if cmd.Flags().Changed("calendar") {
				p.CalendarID = &calendar
			}
			ctx := cmd.Context()
			c, _, err := opts.dial(ctx)
			if err != nil {
				return err
			}
			defer c.Close()
			ev, err := c.Calendar().AddFromMessage(ctx, p)
			if err != nil {
				return err
			}
			if written, err := clix.OutputJSON(ev); err != nil || written {
				return err
			}
			summary := ev.Summary
			if summary == "" {
				summary = "No Title"
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "added event %d to calendar %d: %s\n", ev.ID, ev.CalendarID, summary)
			return err
		},
	}
	cmd.Flags().Int64Var(&calendar, "calendar", 0, "calendar ID from cal ls (default: the account's default calendar)")
	return cmd
}

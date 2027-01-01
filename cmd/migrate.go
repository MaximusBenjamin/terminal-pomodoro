package cmd

import (
	"fmt"
	"slices"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
	"github.com/spf13/cobra"
)

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Upload local SQLite data to Supabase",
	Long:  "One-time migration: reads habits and sessions from ~/.pomo/pomo.db and uploads them to your Supabase account.",
	RunE: func(cmd *cobra.Command, args []string) error {
		if !api.IsLoggedIn() {
			return fmt.Errorf("not logged in — run: tpom login")
		}

		// Open local SQLite
		s, err := store.New()
		if err != nil {
			return fmt.Errorf("opening local database: %w", err)
		}
		defer s.Close()

		// Open Supabase client
		c, err := api.NewClient()
		if err != nil {
			return fmt.Errorf("creating API client: %w", err)
		}
		defer c.Close()

		// --- Migrate habits ---
		localHabits, err := s.ListHabits()
		if err != nil {
			return fmt.Errorf("reading local habits: %w", err)
		}

		remoteHabits, err := c.ListHabits()
		if err != nil {
			return fmt.Errorf("reading remote habits: %w", err)
		}

		// Map remote habits by name to avoid duplicates
		remoteByName := make(map[string]int)
		for _, h := range remoteHabits {
			remoteByName[h.Name] = h.ID
		}

		// What an earlier run has stored is not stored again. Two sessions can
		// have the same subject and start, so keep the length of each.
		remoteSessions, err := c.AllSessionsWithHabits()
		if err != nil {
			return fmt.Errorf("reading remote sessions: %w", err)
		}
		type slot struct {
			habit string
			start int64
		}
		there := make(map[slot][]int)
		for _, sess := range remoteSessions {
			k := slot{sess.HabitName, sess.StartTime.Unix()}
			there[k] = append(there[k], sess.ActualSecs)
			if _, exists := remoteByName[sess.HabitName]; !exists {
				remoteByName[sess.HabitName] = sess.HabitID // archived since
			}
		}

		// Map local habit ID -> remote habit ID
		habitIDMap := make(map[int]int)
		localNames := make(map[int]string)

		for _, h := range localHabits {
			localNames[h.ID] = h.Name
			if remoteID, exists := remoteByName[h.Name]; exists {
				habitIDMap[h.ID] = remoteID
				fmt.Printf("  habit %q already exists (remote id %d)\n", h.Name, remoteID)
			} else {
				newID, err := c.AddHabit(h.Name, h.Color)
				if err != nil {
					return fmt.Errorf("creating habit %q: %w", h.Name, err)
				}
				habitIDMap[h.ID] = newID
				fmt.Printf("  habit %q created (remote id %d)\n", h.Name, newID)
			}
		}

		// --- Migrate sessions ---
		localSessions, err := s.RecentSessions(-1) // SQLite: no limit
		if err != nil {
			return fmt.Errorf("reading local sessions: %w", err)
		}

		if len(localSessions) == 0 {
			fmt.Println("No sessions to migrate.")
			return nil
		}

		fmt.Printf("\nMigrating %d sessions...\n", len(localSessions))

		// Equal lengths find each other first; what is left in there then had its
		// length changed in the account.
		stored := make(map[int]bool)
		for _, sess := range localSessions {
			k := slot{localNames[sess.HabitID], sess.StartTime.Unix()}
			if i := slices.Index(there[k], sess.ActualSeconds); i >= 0 {
				there[k] = slices.Delete(there[k], i, i+1)
				stored[sess.ID] = true
			}
		}

		migrated := 0
		already := 0
		skipped := 0
		for _, sess := range localSessions {
			remoteHabitID, ok := habitIDMap[sess.HabitID]
			if !ok {
				skipped++
				continue
			}
			if stored[sess.ID] {
				already++
				continue
			}
			k := slot{localNames[sess.HabitID], sess.StartTime.Unix()}
			if len(there[k]) > 0 {
				there[k] = there[k][1:]
				already++
				continue
			}

			err := c.CreateManualSession(
				remoteHabitID,
				sess.StartTime,
				sess.EndTime,
				sess.ActualSeconds,
			)
			if err != nil {
				fmt.Printf("  warning: failed to migrate session %d: %v\n", sess.ID, err)
				skipped++
				continue
			}
			migrated++
		}

		fmt.Printf("\nDone! %d sessions migrated, %d already in your account, %d skipped.\n", migrated, already, skipped)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(migrateCmd)
}

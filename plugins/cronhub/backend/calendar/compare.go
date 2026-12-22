package calendar

import "time"

const MinimumMigrationOccurrences = 10

type MigrationComparison string

const (
	MigrationMatches         MigrationComparison = "matches"
	MigrationDiffers         MigrationComparison = "occurrences_differ"
	MigrationInsufficient    MigrationComparison = "insufficient_occurrences"
	MigrationInvalidEvidence MigrationComparison = "invalid_occurrence_order"
)

// CompareMigration compares independent source and CronHub occurrence lists
// for the same preview window and limit. Only MigrationMatches meets the
// occurrence comparison requirement for automatic migration.
func CompareMigration(source, proposed []time.Time) MigrationComparison {
	for _, instants := range [][]time.Time{source, proposed} {
		for index := 1; index < len(instants); index++ {
			if !instants[index-1].Before(instants[index]) {
				return MigrationInvalidEvidence
			}
		}
	}
	for index := range min(len(source), len(proposed)) {
		if !source[index].Equal(proposed[index]) {
			return MigrationDiffers
		}
	}
	if len(source) != len(proposed) {
		return MigrationDiffers
	}
	if len(source) < MinimumMigrationOccurrences {
		return MigrationInsufficient
	}
	return MigrationMatches
}

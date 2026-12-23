# Example: Each weekend does not count, for all SLOs of the environment prod
# that are not of the team payments. It also applies to SLOs that match later.
resource "oodle_slo_correction" "weekend" {
  slo_query   = "env:prod -team:payments"
  category    = "Outside Business Hours"
  description = "The business is closed on weekends."

  # The first occurrence starts on a Saturday at midnight in New York. With the
  # timezone, each occurrence keeps this local time when the clocks change.
  start         = "2027-01-09T00:00:00-05:00"
  rrule         = "FREQ=WEEKLY;BYDAY=SA,SU"
  duration_secs = 86400
  timezone      = "America/New_York"
}

# Example: One planned maintenance of one SLO
resource "oodle_slo_correction" "database_upgrade" {
  slo_id      = oodle_slo.checkout_availability.id
  category    = "Scheduled Maintenance"
  description = "Database upgrade"
  start       = "2027-01-09T02:00:00Z"
  end         = "2027-01-09T04:00:00Z"
}

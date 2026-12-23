# Example: The share of good requests, with both alerts.
#
# Each expression counts 5 minutes and adds the counts up over the window. The
# step is equal to the inner range, so that each event counts one time.
resource "oodle_slo" "checkout_availability" {
  name           = "Checkout availability"
  description    = "Customers can pay for their orders."
  service        = "checkout"
  env            = "prod"
  window         = "30d"
  target_percent = 99.9

  good_expr  = "sum_over_time((sum(increase(http_requests_total{service=\"checkout\",code!~\"5..\"}[5m])) or vector(0))[30d:5m])"
  total_expr = "sum_over_time((sum(increase(http_requests_total{service=\"checkout\"}[5m])) or vector(0))[30d:5m])"

  labels = {
    team = "payments"
  }

  alerts = {
    # Alerts when most of the error budget is used.
    error_budget = {
      critical_percent = 75
      warning_percent  = 50
      notifier_ids     = [oodle_notifier.oncall.id]
    }
    # Alerts on a sudden outage. Without burn_rate, Oodle uses the recommended
    # limit.
    burn_rate = {
      period       = "1h"
      notifier_ids = [oodle_notifier.oncall.id]
    }
  }
}

# Example: The share of time in which the latency is good. The expression is 1
# in a good interval and 0 in a bad one. The SLO also has a status for each
# region.
resource "oodle_slo" "search_latency" {
  name           = "Search latency"
  service        = "search"
  kind           = "time_slice"
  target_percent = 99.5
  group_by       = ["region"]

  # With no requests the latency is NaN, which would be bad time. "> -Inf"
  # leaves it out.
  good_expr = "(histogram_quantile(0.95, sum by (le, region) (rate(http_request_duration_seconds_bucket{service=\"search\"}[5m]))) > -Inf) < bool 0.5"
}

# Example: The share of time in which no monitor has a critical alert, in
# three windows. Oodle writes the expression.
resource "oodle_slo" "checkout_uptime" {
  name           = "Checkout uptime"
  service        = "checkout"
  kind           = "monitor"
  monitor_ids    = [oodle_monitor.checkout_errors.id, oodle_monitor.checkout_latency.id]
  window         = "7d"
  target_percent = 99.9

  more_windows = [
    { window = "30d", target_percent = 99.5, warning_percent = 99.8 },
    { window = "90d", target_percent = 99 },
  ]

  # Only these users, the creator and the admins can change the SLO.
  editors = ["owner@example.com"]
}

# Platform team's notification policy - Opsgenie for critical, general Slack for warnings
resource "oodle_notification_policy" "platform_team" {
  name = "platform_team_policy"
  notifiers = {
    critical = [oodle_notifier.platform_opsgenie.id]
    warn     = [oodle_notifier.general_slack.id]
  }
}

# Critical services policy - both Opsgenie and dedicated Slack for critical, general Slack for warnings
resource "oodle_notification_policy" "critical_services" {
  name = "critical_services_policy"
  notifiers = {
    critical = [oodle_notifier.platform_opsgenie.id, oodle_notifier.critical_slack.id]
    warn     = [oodle_notifier.critical_slack.id]
  }
}

# Default notification policy - general Slack for all alerts
resource "oodle_notification_policy" "default" {
  name = "default_policy"
  notifiers = {
    critical = [oodle_notifier.general_slack.id]
    warn     = [oodle_notifier.general_slack.id]
  }
}

# Team routing - send each alert to the notifiers of its team, by its labels.
# Routes are checked in order. A critical core alert matches the first route,
# which pages, and `continue` lets the second route post it to chat too.
# Each route keeps its own repeat interval. Alerts that match no route go
# to the notifiers of the policy. Monitors use this policy when they name it.
resource "oodle_notification_policy" "teams" {
  name = "team_routing_policy"
  notifiers = {
    critical = [oodle_notifier.general_slack.id]
    warn     = [oodle_notifier.general_slack.id]
  }
  routes = [
    {
      matchers = [
        { type = "=", name = "team", value = "platform" },
        { type = "=", name = "severity", value = "critical" },
      ]
      notifiers       = { any = [oodle_notifier.platform_opsgenie.id] }
      continue        = true
      repeat_interval = "4h"
    },
    {
      matchers        = [{ type = "=", name = "team", value = "platform" }]
      notifiers       = { any = [oodle_notifier.critical_slack.id] }
      repeat_interval = "1d"
      routes = [
        {
          # Group SLO alerts by the SLO. Without notifiers, a child route
          # sends to the notifiers of its parent.
          matchers = [{ type = "=~", name = "monitoring_id", value = "slo-.*" }]
          group_by = ["alertname", "slo_id"]
        },
      ]
    },
  ]
}

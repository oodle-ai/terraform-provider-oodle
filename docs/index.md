---
page_title: "Oodle Provider"
subcategory: ""
description: |-
  Manage Oodle resources as code with Terraform. Oodle is observability built for agents.
---

# Oodle Provider

Manage [Oodle](https://oodle.ai) resources as code with Terraform. Oodle is observability built for agents. It ingests everything without sampling, made affordable by Oodle's architecture, and it lets agents debug production software and other agents on a platform built for many concurrent queries over unsampled data.

Oodle offers two products on one platform, Full Stack Observability and Agent Observability. This provider manages resources for both. You need an Oodle account to use it. Read the [Oodle docs](https://docs.oodle.ai), or [sign up](https://us1.oodle.ai/signup) for a 2-week free trial.

## What you can manage

| Product | What you can manage | Resources |
|---|---|---|
| Full Stack Observability | Monitors and alerting | `oodle_monitor`, `oodle_notifier`, `oodle_notification_policy`, `oodle_muting_rule`, `oodle_muting_schedule`, `oodle_synthetic_monitor` |
| Full Stack Observability | SLOs | `oodle_slo`, `oodle_slo_correction` |
| Full Stack Observability | Metrics, log metrics and dashboards | `oodle_logmetrics`, `oodle_metric_drop_rule`, `oodle_grafana_dashboard`, `oodle_grafana_folder` |
| Full Stack Observability | Cloud integrations | `oodle_aws_integration`, `oodle_azure_integration` |
| Agent Observability | Datasets | `oodle_genai_dataset`, `oodle_genai_dataset_item`, `oodle_genai_dataset_schedule` |
| Agent Observability | Evals | `oodle_genai_eval_template`, `oodle_genai_evaluator`, `oodle_genai_code_library`, `oodle_genai_llm_connection` |
| Agent Observability | Prompts and experiment webhooks | `oodle_genai_prompt`, `oodle_genai_webhook` |

Data sources list existing monitors, notifiers, notification policies, log metrics rules, Grafana dashboards and Grafana folders.

## Example Usage

```terraform
terraform {
  required_providers {
    oodle = {
      source = "registry.terraform.io/oodle-ai/oodle"
    }
  }
}

# These can also be set as environment variables:
# export OODLE_DEPLOYMENT=https://us1.oodle.ai/
# export OODLE_INSTANCE="my-instance"
# export OODLE_API_KEY="my-api-key"
provider "oodle" {
  deployment_url = "https://us1.oodle.ai/"
  instance       = "my-instance"
  api_key        = "my-api-key"
}

# Example usage of notifier, notification policy and monitor.
# Refer to resource documentation on all configurable fields
# of these resources.
resource "oodle_notifier" "notifier_test1" {
  name = "terraform_test_notifier"
  type = "pagerduty"
  pagerduty_config = {
    service_key   = "foo"
    send_resolved = true
  }
}

resource "oodle_notification_policy" "test1" {
  name = "terraform_test_policy"
  notifiers = {
    critical = [oodle_notifier.notifier_test1.id]
  }
}

resource "oodle_monitor" "test1" {
  name         = "terraform_test"
  promql_query = "sum(rate(oober_food_delivery_revenue_usd[3m]))"
  conditions = {
    critical = {
      value     = 1210000
      operation = ">"
      for       = "3m"
    }
  }
  notification_policy_id = oodle_notification_policy.test1.id
}
```

## Authentication

Set each argument in the `provider "oodle"` block, or set its environment variable. A value in the block wins over the environment variable. In Oodle, open Settings, then View API Key, to find your instance name and API key.

- `deployment_url` (String) The URL of your Oodle deployment, for example `https://us1.oodle.ai/`. Environment variable `OODLE_DEPLOYMENT`.
- `instance` (String) Your Oodle instance name. Environment variable `OODLE_INSTANCE`.
- `api_key` (String, Sensitive) Your Oodle API key. Environment variable `OODLE_API_KEY`.

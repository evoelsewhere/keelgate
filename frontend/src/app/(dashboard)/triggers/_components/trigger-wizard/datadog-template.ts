import type { SourceTemplate } from '@keelgate/shared/api';

/** Test support: the template of Datadog as the API serves it, from backend/internal/triggers/templates/datadog.yaml. */
export const DATADOG_TEMPLATE: SourceTemplate = {
  id: 'datadog',
  name: 'Datadog',
  icon: 'datadog',
  description: 'Monitors that alert and recover, through the Webhooks integration.',
  docs: 'https://docs.datadoghq.com/integrations/webhooks/',
  checked: '2026-12-27',
  source: {
    provider: 'alert',
    config: {
      event_id: {
        path: 'id',
      },
      status_words: {
        'No Data': 'firing',
        'Re-No Data': 'firing',
        'Re-Triggered': 'firing',
        'Re-Warn': 'firing',
        Recovered: 'resolved',
        Renotify: 'firing',
        Triggered: 'firing',
        Warn: 'firing',
      },
      verification: {
        method: 'bearer',
      },
    },
  },
  steps: [
    {
      text: 'In Datadog, open Integrations, search for Webhooks and open its tile.',
    },
    {
      text: 'Under Custom Variables, add a variable with this name and value, and tick "hide from view".',
      copy: [
        {
          label: 'Variable name',
          text: 'AGENTS_TOKEN',
        },
        {
          label: 'Variable value',
          text: '[[secret]]',
        },
      ],
    },
    {
      text: 'Add a webhook with this name and URL.',
      copy: [
        {
          label: 'Name',
          text: 'agents',
        },
        {
          label: 'URL',
          text: '[[address]]',
        },
      ],
    },
    {
      text: 'Replace the payload of the webhook with this one. Leave "Encode as form" off.',
      copy: [
        {
          label: 'Payload',
          text: '{\n  "id": "$ID",\n  "alert": {\n    "status": "$ALERT_TRANSITION",\n    "key": "$ALERT_CYCLE_KEY",\n    "title": "$EVENT_TITLE",\n    "severity": "$ALERT_PRIORITY",\n    "text": "$TEXT_ONLY_MSG",\n    "resource": "$ALERT_SCOPE",\n    "url": "$LINK",\n    "tool": "Datadog"\n  },\n  "monitor_id": "$ALERT_ID",\n  "query": "$ALERT_QUERY",\n  "transition": "$ALERT_TRANSITION",\n  "tags": "$TAGS"\n}\n',
          payload: true,
        },
      ],
    },
    {
      text: 'Tick Custom Headers, paste this and save.',
      copy: [
        {
          label: 'Custom headers',
          text: '{"Authorization": "Bearer $AGENTS_TOKEN"}\n',
        },
      ],
    },
    {
      text: 'Put this into the message of each monitor that should start the agent, outside of any condition such as is_alert, so that it is told of the recovery too.',
      copy: [
        {
          label: 'Handle',
          text: '@webhook-agents',
        },
      ],
    },
    {
      text: 'Press Test Notifications on such a monitor, choose Alert and run the test.',
    },
  ],
  trigger: {
    event_type: 'alert.firing',
    alert_over: 'tell',
    prompt:
      'A Datadog monitor alerts: {{ alert.title }}\n\nScope: {{ alert.resource }}\nSeverity: {{ alert.severity }}\nQuery: {{ query }}\nMessage: {{ alert.text }}\nLink: {{ alert.url }}\n\nFind out what is wrong and why. Say what you found, what proves it, and what to do next.\n',
  },
};

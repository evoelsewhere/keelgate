package agents

// RuntimeInstancesChannel is the Redis pub/sub channel on which keelgate-agents publishes a change of the instance
// registry. The enforcement proxy subscribes and drops its cache of the instance named in the payload
// (docs/adr/2026-12-15-docker-runtime.md, Decision 3). The payload is JSON:
//
//	{"op":"bound|removed|lost","id":"<container id>","tenant_id":"...","addr":"172.30.0.12","generation":2}
//
// The row is written first and the change published after, so a subscriber that refetches on the message never reads a
// row older than the event. A message lost with a failed publish is healed by the cache's maximum age.
const RuntimeInstancesChannel = "keelgate:runtime:instances"

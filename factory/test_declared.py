"""Holds the declared agents and triggers to flow.json. A stage without its trigger would stop every ticket there."""

import json
import unittest
from pathlib import Path

import yaml

HERE = Path(__file__).parent
FLOW = json.loads((HERE / "flow.json").read_text("utf-8"))


def load(name):
    return [doc for doc in yaml.safe_load_all((HERE / "keelgate" / name).read_text("utf-8")) if doc]


AGENTS = {a["metadata"]["name"]: a["spec"] for a in load("agents.yaml")}
TRIGGERS = {t["metadata"]["name"]: t["spec"] for t in load("triggers.yaml")}


class DeclaredTest(unittest.TestCase):
    def test_each_stage_starts_its_agents(self):
        started = {(t["match"]["label.name"][0], t["eventType"], t["agent"])
                   for t in TRIGGERS.values() if "label.name" in t.get("match", {})}
        wanted = {("stage:" + s["name"], {"issue": "issues", "pull": "pull_request"}[s["on"]], agent)
                  for s in FLOW["stages"] for agent in s["agents"]}
        # The first build starts on the issue, where there is no pull request yet.
        wanted.add(("stage:build", "issues", "builder"))
        self.assertEqual(started, wanted)

    def test_webhooks_listen_to_this_repository_only(self):
        for name, spec in TRIGGERS.items():
            if spec.get("kind") != "scheduled":
                self.assertEqual(spec["match"]["repository.full_name"], [FLOW["repo"]], name)

    def test_comment_trigger_names_the_bot_and_takes_listed_people_only(self):
        spec = TRIGGERS["factory-comment"]
        self.assertEqual(spec["matchContains"]["comment.body"], ["@" + FLOW["mention"]])
        # The bot is a member of the organization. A role would let its own comments start runs.
        restriction = spec["senderRestriction"]
        self.assertNotIn("roles", restriction)
        self.assertTrue(restriction["ids"])
        self.assertFalse({i.lower() for i in restriction["ids"]} & {b.lower() for b in FLOW["bots"]})
        self.assertLessEqual({p.lower() for p in FLOW["people"]}, {i.lower() for i in restriction["ids"]})

    def test_every_agent_has_a_station_and_a_trigger(self):
        self.assertEqual({t["agent"] for t in TRIGGERS.values()}, set(AGENTS))
        for name, spec in AGENTS.items():
            self.assertTrue((HERE / "stations" / f"{name}.md").is_file(), name)
            self.assertIn(f"stations/{name}.md", spec["systemPrompt"])

    def test_environments_exist(self):
        names = {e["metadata"]["name"] for e in load("environments.yaml")}
        for name, spec in AGENTS.items():
            self.assertIn(spec["environments"][0]["name"], names, name)

    def test_a_write_comes_with_its_read(self):
        """keelgate matches an action exactly: issues:write alone cannot read an issue."""
        for name, spec in AGENTS.items():
            for connector in spec["connectors"]:
                for action in connector["actions"]:
                    self.assertIn(action.replace(":write", ":read"), connector["actions"], name)

    def test_only_the_builder_writes_code_and_nobody_writes_workflows(self):
        for name, spec in AGENTS.items():
            for connector in spec["connectors"]:
                self.assertEqual("contents:write" in connector["actions"], name == "builder", name)
                self.assertNotIn("workflows:write", connector["actions"])
                self.assertEqual(connector["resources"], [FLOW["repo"].split("/")[1]], name)
            self.assertGreater(spec["budget"]["perRunLimitUSD"], 0, name)


if __name__ == "__main__":
    unittest.main()

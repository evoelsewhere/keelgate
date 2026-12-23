# Create a Grader

In keelgate, a Grader scores every run of one agent against a fixed set of questions. You write one on the agent's **Grades** tab, or declare it as a `Grader` file. See [Graders](../concepts/graders.md) for how answers become verdicts.

## Write it in the console

Open the agent, go to **Grades** and choose **New Grader**. Whoever may change the agent may change its Graders, also when the agent is declared in a file, unless the tenant's `apiAuthoring` is `Disabled`.

1. Say in one line what the Grader checks, and give it a name. A minimum pass rate is optional.
2. Choose the model. The list has the decision models you may use: a Grader asks its model once for every run, so you need `inference:<family>:<name>:use` for it, and `inference:list` to see the list.
3. Write the questions. A new Grader starts with one yes or no question, which is all most Graders need. See [Write the questions](#write-the-questions).
4. Under **Advanced**, limit the Grader to the runs a yes or no question applies to, and set the thresholds if the defaults do not fit. A question can have thresholds of its own.
5. Choose **Create Grader**. A refused save keeps what you typed and marks each field that is wrong.

**Edit** changes the Grader. A change of the model, the thresholds, the applies-when question or a question makes a new version, and recent runs are graded again. If somebody else saved the Grader after you opened it, the form says so and saves nothing. Deleting a Grader removes its grades. Deleting an agent removes the Graders written for it in the console.

## Or declare it in a file

A declared Grader needs its agent, a declared `Agent`, and its model, a declared `VirtualModel`. They can be applied together, in any order. A name belongs to the console or to a file: the console shows a Grader of a file and cannot change it, and `keelgate apply` neither changes nor removes a Grader of the console. It refuses a file with the name of one.

Put the Grader in the [declared directory](declarative-resources.md#where-the-files-live), next to its agent:

```yaml
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Grader
metadata:
  name: code-reviewer-review
spec:
  agent: code-reviewer
  description: Checks that a review reports correctness problems.
  model: { family: typesafe, name: jev-1-14 }
  minPassRate: 90%
  appliesWhen: Was the agent asked to review a pull request?
  questions:
    - name: posted-review
      type: boolean
      question: Did the agent post a review through its own tool calls?
      expect: true
    - name: findings
      type: scale
      question: How many correctness problems did the review report?
      levels:
        - { name: no-review, description: No review was posted }
        - { name: none-found, description: No correctness problems }
        - { name: some, description: One or more correctness problems }
      accept: [none-found, some]
      skipOn: [no-review]
```

| Field | Default | What it sets |
| --- | --- | --- |
| `agent` | | The agent of the same tenant whose runs the Grader scores |
| `description` | | One line on what the Grader checks, shown as its name in the console |
| `model` | | The decision model, as `family` and `name` |
| `questions` | | 1 to 32 questions |
| `appliesWhen` | Every run | A yes or no question that decides whether a run is graded |
| `threshold` | `pass: 0.7`, `fail: 0.3` | The band that turns a probability into a verdict. A question can set its own |
| `minPassRate` | None | The share of the last 30 graded runs that must pass |

Apply it:

```powershell
docker compose run --rm config apply /etc/keelgate/declared
```

The command prints a line for a Grader it did not apply, with the reason. A Grader with no such line is scoring runs. It also shows on the agent's **Grades** tab.

## Write the questions

Ask about what the agent did or reported. The model sees only the run. Each question takes a unique `name`, the `question` text and a `type`:

- **`boolean`:** set `expect` to the answer that passes.
- **`choice`:** list `options`, and the ones that pass in `accept`. keelgate adds a `none` option.
- **`scale`:** list `levels`, lowest first, and the ones that pass in `accept`. A scale needs a `skipOn` level.

Give each option and level a `name` and a `description`. The model reads the description. `skipOn` lists the answers that skip the question. An answer cannot be in both `accept` and `skipOn`.

## Read the grades

A Grader scores runs that end after it is saved or applied.

- **Run page:** the **Grades** section of the rail shows each Grader's verdict and each question's verdict and probability.
- **Agent Grades tab:** each Grader's pass rate and standing, failing Graders first. Choose a Grader to see its answers and the runs that failed or were uncertain on each question.
- **Agent Runs tab:** filter runs by Grader, question and verdict. A Grader page links here for each question's failed runs.

You can also read grades through the API, or with the `graders.list`, `graders.get` and `runs.list` tools in the keelgate MCP server:

| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/runs/{id}/grades` | The run's grade for each Grader |
| `GET /api/v1/agent-types/{id}/graders` | Each Grader of the agent with its standing |
| `GET /api/v1/agent-types/{id}/graders/{name}` | One Grader with its spec and per-question results |
| `GET /api/v1/runs?grader=&question=&verdict=` | Runs filtered by grade |

Anyone who can read the agent's runs can read its grades. See [Policy and roles](policy-and-roles.md#per-agent-access).

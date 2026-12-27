# Contributing

Thanks for wanting to help with keelgate. Right now the most useful thing you can do is tell us where it falls short, whether that's a bug, a missing feature or a guide that didn't work when you followed it. Code is welcome too, and for anything bigger than a small fix, open an issue first and we'll work out the design with you.

Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md). Report vulnerabilities privately through the [security policy](SECURITY.md).

## Open an issue

Have a look through [existing issues](https://github.com/evoelsewhere/keelgate/issues) first. If nobody has raised it yet, open a new one for a single problem. A focused issue is much easier for us to pick up than one covering several things.

- **Bug:** the keelgate version or commit, how keelgate is installed, the steps that reproduce it, what you expected and what happened. Include logs or error messages.
- **Feature:** the problem and who it affects. Describe the problem before proposing a solution.
- **Question:** look in the [documentation](https://keelgate.evoelsewhere.asia/docs/) first. If it does not answer, open a documentation issue: a question it leaves open is a gap in it.

## Check the docs

The [documentation](https://keelgate.evoelsewhere.asia/docs/) is written against the code. Its pages are in [`website/src/content/docs`](website/README.md). We'd especially love help with the guides. Follow one against a real install, and when a step is wrong, unclear or missing, open an issue with the page and the step. If you can see the fix, a pull request is just as welcome, and you don't need a running keelgate to change the docs.

## Change the code

Get keelgate running with `make setup`, then `make up`. [ARCHITECTURE.md](ARCHITECTURE.md) explains how the services fit together.

Small fixes don't need any discussion first. Reference or open the issue, and include tests. For a new feature or a bigger change, talk it through with us in an issue before you write code. A spec on the issue comes first, as [the factory](https://github.com/evoelsewhere/keelgate-factory) describes.

Issues labelled [good first issue](https://github.com/evoelsewhere/keelgate/issues?q=state%3Aopen%20label%3A%22good%20first%20issue%22) are a good place to start. If one isn't assigned yet, leave a comment and we'll hand it to you.

### Before you open a pull request

- `make check` passes. The pre-commit hook runs it. It is fast and covers only what the change touches.
- CI passes. CI is the full gate. `make check-all` runs every check locally, whatever the change touches.
- Tests cover the change.
- Documentation reflects the change.
- The change adds no inline `//nolint` or `eslint-disable` directives.

### Commits and pull requests

- Each pull request branches from `main` and holds one change.
- Commits follow Conventional Commits with an optional scope, such as `fix(policy): fail closed on unbound and unverified delegation tokens`.
- The description references the issue that holds the spec, and shows [evidence](#evidence) that the change works.
- Commits are signed. `make hooks` runs as part of `make setup` and configures signing with your SSH key and registers the key with GitHub through the `gh` CLI. Without `gh`, add the key on GitHub under **Settings** → **SSH and GPG keys** as a **Signing key**.

### Evidence

The **Evidence** check reads the description of a pull request and fails until it shows that the change works. Edit the description and the check runs again.

- **What and why**: what was wrong or missing, and what the change does about it. A sentence or two at least.
- **How it was tested**: a code block with the command you ran after `$ `, and what it printed below it. For a fix, show the test failing before the change and passing after it. A change of documentation needs no output.
- **Screens**, when the change touches what the console shows (`.tsx` or `.css` in `frontend/src`): a picture or a video for each size, uploaded to the pull request. Show the state that changed, not only the page it is on.

- **Checklist**: every item of the template, ticked. Leave an item open when it does not apply, and write why after it: `n/a: no SQL here`. A change of documentation needs none.

| Heading | Width |
|---|---|
| `### Mobile` | 375 pixels |
| `### Tablet` | 768 pixels |
| `### Laptop` | 1280 pixels |
| `### Desktop` | 1920 pixels |

Storybook shows each component and page without a running install: `pnpm storybook` in `frontend`.

The check sees that the evidence is there, not that it is true. A reviewer reads it. When a change cannot have any, such as a renamed file, a maintainer sets the label `evidence-waived` and says why. We close pull requests that nobody has tried, whether a person or an AI wrote them.

Contributions are accepted under the [Apache License 2.0](LICENSE).

## Developer Certificate of Origin

Every commit in a pull request from a fork must be signed off under the [Developer Certificate of Origin](https://developercertificate.org/). A sign-off states that you wrote the change or have the right to submit it under the project's licence. It is a line at the end of the commit message with the commit author's name and email:

```
Signed-off-by: Jane Doe <jane@example.com>
```

`make hooks` installs a hook that adds the line to every commit. Without the hook, commit with `git commit -s`. The DCO check fails a pull request from a fork with any commit that is not signed off. To sign off commits already on your branch, rebase them and push again:

```bash
git rebase --signoff origin/main
git push --force-with-lease
```

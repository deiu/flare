# harness: the harness files in Git

- `harness/dryrun/prompt.md`: the prompt of the dry run agent, with the placeholders `{{RUN}}`, `{{REPOS}}` and `{{REPORT}}`. It holds only the task, the safety rules and the report form. It names no past problem, so that it does not steer the agent. It says that a failure caused by the sandbox is a limit of the run.
- `harness/layer2/targets.yaml`: the public repos and images of layer 2, pinned by commit and digest.
- `harness/layer2/reviews.json`: layer 2 reviews, with public names only. The clone folder is written as `$LAYER2`.
- Layer 3 reviews are not here: they are marks in the real engine database.

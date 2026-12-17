# Deploy preview slot

The `deploy` plugin defines the UI slot `deploy.rolloutPreview`, where another
plugin can show what a rollout would change, such as the commits it would ship.
A plugin fills it with a placement, listing `deploy` in `dependencies` as for
the point `deploy.step`.

The deploy dialog draws the placements once the user has typed a ref, with that
ref, and each stack's card on the Deployments page draws them with no ref, for
what the stack's next rollout would change before the user has chosen one.

```ts
type RolloutPreviewProps = {
  stack: string; // the stack's ID
  gitRef: string; // the git ref typed so far; "" on the Deployments page
};
```

A component reads what it shows with its own plugin's methods, and draws
nothing when it has nothing to show, such as for a stack with no earlier
rollout. `deploy.Status` returns the rollout the stack runs now, which is what
a preview compares with.

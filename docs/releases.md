# Releasing Stack Orchestrator

The [Release workflow](../.github/workflows/release.yml) runs after CI passes
on the current head of `main`. [release-please](https://github.com/googleapis/release-please)
keeps one pull request open for the next versions and changelogs. Merging
that PR creates tags and releases. Review the components in the PR before
merging, especially when a change spans the app and a plugin.

## Which version changes?

Keep Conventional Commit subjects when squash-merging. Use `fix` or `perf`
for a patch, `feat` for a minor version and `!` for a breaking change.
Documentation and CI changes alone don’t trigger a release.

| Changed paths | Release |
| --- | --- |
| Outside `plugins/` | Desktop and server share `vX.Y.Z` |
| `plugins/<id>/` | Independent `plugin-<id>/vX.Y.Z`, matching the version in `plugin.json` and `package.json` |
| `plugins/ui/` | Shared package and its dependent plugins. The package has no installable archive. |
| `plugins/hello/` | Example only |

Release Please assigns commits by **files changed**. A commit that touches
two plugins can put the same message in both changelogs, even with a scope
like `feat(git)`. Split unrelated changes by plugin. For a shared change,
describe the effect on both plugins. When merging several scoped commits,
keep them separate and avoid repeating their subjects in the merge message.

Register a new plugin in the [configuration](../release-please-config.json).
The [version manifest](../.release-please-manifest.json) records the last
published version. Use `0.0.0` for an unpublished plugin so its first release
uses the shared `initial-version` of `0.1.0`. Later versions advance
independently of the app and its [host APIs](plugins/README.md#change-a-contract).

CI checks the first release against `initial-version` and compares each
workspace package and lockfile entry with the release manifest. Installable
plugins must also match their `plugin.json`. Run `node build/check-release-versions.mjs`
on the release commit to repeat the check against its first parent.

## Verify a release

- **App.** The draft becomes GitHub’s latest release once the Linux clients
  and all four standalone server archives are attached. The universal macOS
  ZIP and DMG arrive in a second job. Check `SHA256SUMS` after both jobs have
  finished. It also covers `desktop-api.txt`, which pairs the app version
  with its [desktop API version](../internal/plugin/host/desktop-api.version)
  for plugin compatibility checks.
- **Plugin.** Check the platform ZIPs on the plugin’s own release and its
  entry in `catalogue.json` on the `plugins` release. The
  [packaging script](../build/plugin-release.sh) rejects mismatched versions.
  Plugins build in parallel. One [publisher](../build/publish-plugins.sh)
  verifies every planned archive, uploads each plugin’s ZIPs and updates
  the catalogue once. If a build fails, rerun the failed jobs to finish the
  batch. Build artifacts are retained for seven days.
- **Updates.** Verify downloads without signing in. The
  [release client](../internal/release) uses anonymous requests for app and
  server updates, SSH installation and plugin discovery.

## Rebuild or troubleshoot

Before publication, hosted runners open the archived clients with a fresh
profile and check the version, empty plugin list, connection and repository
discovery. The macOS runner also compares the disk image with the ZIP and
tests launchd and the login Keychain.

Run **Release** manually with an existing app or plugin release tag to
**replace its published downloads**. A newer fix needs a new tag. For local
testing use the [development build](development.md#build-the-desktop-app).

When reproducing a release locally, set `APP_RELEASE` to the version without
the leading `v`. For example, `APP_RELEASE=0.2.0 wails task release:mac`
sets the bundle version and the [Go build stamp](../build/release-stamp.sh)
that the updater reads. The macOS app uses an ad-hoc signature and ships
without Developer ID signing or notarisation.

## Release Please authentication

Release Please uses a short-lived GitHub App token so its pull requests run
CI. Install the App on this repository only, with read and write access to
contents, issues and pull requests. Webhooks are unnecessary.

Set the Actions variable `RELEASE_PLEASE_CLIENT_ID` to the App’s client ID
and the secret `RELEASE_PLEASE_PRIVATE_KEY` to its PEM key. To rotate the
key, replace the secret and verify the next release PR before revoking the
old key. Manual rebuilds use the workflow token and do not need the App.

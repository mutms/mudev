# mudev usage

The full command reference. For what mudev is and the two things most people need — cloning a
recipe and adding a plugin — see the [README](../README.md); this document covers the whole
workspace workflow.

| Command                         | What it does                                                      |
|---------------------------------|-------------------------------------------------------------------|
| `clone <recipe> <dir>`          | assemble a tree into `<dir>` (`.` for here); idempotent, resumable |
| `list`                          | one line per checkout — state, branch, version, release           |
| `status [git args…]`            | git status, only where there is something to report               |
| `fetch`                         | every remote of every checkout, in the recipe's order             |
| `pull`                          | `git pull --ff-only` everywhere; stops at a divergence            |
| `push`                          | push plugins to origin — never core, only on the recorded branch  |
| `git cache [<mirror-url>]`      | create or refresh the git cache that new checkouts borrow from    |
| `git set <key> <value>`         | set a git config value in every repository below this directory   |
| `recipe init`                   | reconstruct `.mudev.json` from the checkouts already in the tree  |
| `recipe update <relpath>`       | fold one checkout's current state into `.mudev.json`              |
| `recipe add <plugin>`           | check a plugin out and record it                                  |
| `recipe prune`                  | forget plugins whose directories are gone                         |
| `recipe reclone`                | apply hand edits of `.mudev.json` to the tree                     |
| `recipe set <key> <value>`      | name the workspace                                                |
| `recipe export [--file x.yaml]` | render the workspace as a portable recipe                         |
| `production export <x.tgz>`     | pack the committed workspace into a deployable tarball            |
| `release set version <v>`       | set `$plugin->version` in every release-managed plugin (5.3+)     |
| `release push`                  | push `MOODLE_XXX_DEV` to `MOODLE_XXX_STABLE` on origin (5.3+)     |
| `release tag`                   | tag every release-managed plugin (5.3+)                           |

## Configuration

With the standard `mpd` layout, mudev finds `/srv/extra/mdl-plugins` and
`/srv/extra/mdl-recipes` automatically.

There are three settings, and each resolves **flag > environment > built-in default**.

| Environment                 | Flag              | Default                  | What                                     |
|-----------------------------|-------------------|--------------------------|------------------------------------------|
| `MUDEV_PLUGINS_DIRECTORY`   | `--plugins-dir`   | `/srv/extra/mdl-plugins` | plugin catalogue                         |
| `MUDEV_RECIPES_DIRECTORY`   | `--recipes-dir`   | `/srv/extra/mdl-recipes` | recipe catalogue                         |
| `MUDEV_GIT_CACHE_DIRECTORY` | `--git-cache-dir` | `/srv/extra/gitcache`    | [git cache](#the-git-cache), empty turns it off |

**There is no git authentication configuration, deliberately.** A recipe names the URL it means
— `git@github.com:…` for a checkout you push from, `https://…` for one you only read — and mudev
hands it to git untouched, whatever the host. Anything else is git's own job and works the same
for every tool on your machine: an SSH agent, a credential helper, or a rewrite rule in
`~/.gitconfig`:

```sh
git config --global url."git@github.com:".insteadOf "https://github.com/"
```

## Assembling a workspace

```sh
ssh mpd-NNN -A
mudev clone mutms/dev/5.2 /srv/projects/mutms52
```

`clone` takes either a catalogue identifier (`vendor/stream/version`) or a path to a recipe
file, and a directory. A directory that does not exist is created, as `git clone` does; an
existing one keeps its owner and permissions. Use `.` for the current directory: the directory
is required, so a forgotten one cannot fill whatever directory you are in. It checks Moodle core out into that directory and every plugin as its own git
repository at its place in the tree, excluded in the surrounding repo so `git status` stays
clean. What it did is recorded step by step in `.mudev.json` (the *live recipe*), and the
command is idempotent: run it again to resume an interrupted clone, or to pick up plugins the
recipe has gained since.

For a MuTMS release, clone the `release` edition (`mudev clone mutms/release/5.2.4.01 mutms52`). It is
one repository at a release tag, with every plugin already merged in, so you get a single
checkout instead of one per plugin.

### The git cache

The git cache `/srv/extra/gitcache` holds bare repositories of Moodle and of every MuTMS plugin.
Every new checkout borrows objects from it (`.git/objects/info/alternates`, the link
`git clone --reference` creates), so a new workspace downloads and stores only what the cache
does not have — a few MB instead of 1 GB of Moodle history each.

Fill it once on a new machine, and run the same command again to refresh it:

```sh
mudev git cache                            # from GitHub
mudev git cache https://git.example.org/   # from a mirror with the same owner/repo names
mudev git cache git@git.example.org        # the same mirror over ssh
```

- It caches `moodle/moodle` and the `origin` of every `mutms/*.yaml` in the plugin catalogue
  that is on github.com, at `<host>/<owner>/<repo>.git`.
- The directory must exist; mudev does not create it. `mpd --vm-setup` does.
- Moodle core always uses the Moodle cache, also when its origin is the MuTMS repository.
  A plugin uses the cache of its `origin`, whether the recipe spells it `https://` or `git@`.
- `clone` and `recipe add` only read the cache, they never refresh it. A read-only cache, for
  example one baked into a container image, works as it is.
- Without a cache, or for a repository that is not in it, `clone` works as before.

Workspaces depend on the cache permanently, so **it must never lose objects**: mudev fetches
without `--prune` and sets `gc.pruneExpire=never`. Never prune it, and delete it only together
with every workspace that uses it.

## Daily driver

```sh
mudev list                       # every checkout, its state, branch and release
mudev list --columns path,state,recorded
mudev list --format=json         # every column, one JSON object per checkout
```

```
.                                      *     MOODLE_502_STABLE...origin/*  2026071600.00  5.2.2+
public/admin/tool/certificate                MOODLE_502_STABLE...origin/*  2026042100     5.0.8
public/admin/tool/mulib                1↑ ≠  MDL-1234-fix...origin/MOOD…   2026060550     v5.0.9.01
public/admin/tool/mutenancy            2↓    MOODLE_502_STABLE...origin/*  2026060552     v5.2.4.01
public/admin/tool/scratch              ?     master
```

Rows are the checkout's path in the tree (`.` is Moodle core). The state column marks `N↑`
unpushed, `N↓` incoming, `*` uncommitted, `≠` on a different branch from the one the recipe
recorded, `?` not recorded in the recipe at all, `✗` recorded but not checked out.

```sh
mudev status           # only the checkouts with something to report
mudev status -s        # …arguments go straight to git
mudev fetch            # every remote of every checkout, with tags
mudev pull             # git pull --ff-only in every checkout
mudev push             # unpushed plugin commits to origin
```

`status` shows a checkout when it has uncommitted changes or unpushed commits, and counts the
quiet ones at the end (`--all` shows everything). Being merely *behind* is not reported there —
that is incoming work, and `mudev list` shows it as `N↓`.

These fan out over the whole workspace, printing a `---- <path> ----` separator above each
checkout's git output. `pull` accepts fast-forwards only: a checkout that has diverged stops the
run right there, so you fix that one repository and run it again — nothing after it was touched.
Checkouts with nothing to pull into (a pinned edition is detached; a new branch may have no
upstream) are skipped rather than treated as failures.

`push` sends each plugin to the branch on `origin` the recipe recorded for it, and leaves Moodle
core alone — its patched base branch is pushed by hand, if ever. A plugin sitting on any other
branch (a feature branch, a detached HEAD) or not recorded in the recipe at all is reported with
a notice and not pushed. Plugins with nothing to push are only counted, and nothing is forced: a
push the remote rejects stops the run there.

`fetch`, `pull` and `push` visit plugins in the order `.mudev.json` records them, which `clone`
takes from the recipe (unrecorded checkouts come last). List dependencies first and they are
pushed first. `list` and `status` are sorted by path.

## Adding a plugin by hand

```sh
mudev recipe add mutms/tool_mulib          # from the catalogue
mudev recipe add ./tool_scratch.yaml       # a plugin that is not in it yet
mudev recipe add mutms/tool_mulib --ref v5.0.9.01
```

The plugin lands at its `relpath` inside the tree, on the branch that serves this workspace's
Moodle, and is recorded in `.mudev.json` — so `list`, `status`, `fetch` and `pull` pick it up
from then on. A plugin already in the workspace is left untouched, which makes the command safe
to repeat, and resolution happens before anything is checked out, so a plugin that serves no
branch of this Moodle is refused with the tree still clean.

Exactly the plugin you asked for is added. What its branch declares it **requires** is reported
when the workspace does not have it, but never installed: composing a dev site is your decision,
and Moodle checks dependencies at install time anyway.

Removing one goes the other way round — you delete it, mudev catches up:

```sh
rm -rf public/admin/tool/mulib
mudev recipe prune
```

mudev does not delete plugin code. A checkout can hold uncommitted changes, unpushed commits or
a stash that no recipe knows about and nothing here could give back, so that call is yours.
`prune` then drops from `.mudev.json` every plugin that is recorded but no longer in the tree,
and cleans up the exclude that hid each one from its containing repository. It touches no git
repository and no working tree, and `mudev list` marks exactly what it would remove with `✗`, so
the listing is the preview. A directory that is still there but is no longer a git checkout is
reported and left recorded — that is a plugin whose `.git` went missing, not a deleted one.

This deliberately leaves the workspace differing from the recipe it was assembled from; the
closing line says so.

`fetch` contacts **every** remote a checkout has, `origin` first and the rest alphabetically. A
remote that is unreachable is reported and stepped over; an unreachable `origin` stops the run.

## Applying hand edits to `.mudev.json`

`.mudev.json` is a complete recipe, so it can be edited like one. `recipe reclone` then assembles
the workspace again from that file, which is how an edit reaches the tree. The usual reason is
switching a workspace cloned from a public recipe over to ssh remotes:

```sh
mudev clone mutms/dev/5.3 ws && cd ws
sed -i 's|https://github.com/mutms/|git@github.com:mutms/|' .mudev.json
mudev recipe reclone
mudev fetch
```

What it does, per entry:

- **A checkout that already exists** gets the entry's remotes added, or re-pointed where the URL
  differs — each change is printed. Nothing else happens to it: it is not fetched, pulled or
  switched, even when you edited the entry's `ref`, because you may be on a feature branch. Run
  `mudev fetch` afterwards to use the new remotes.
- **An entry with no checkout** is checked out like any new plugin. A bare
  `{"name": "mutms/tool_mulib"}` resolves in the plugin catalogue, exactly as in a recipe, and is
  written back flattened.

It only ever adds. A remote you deleted from an entry stays in the checkout — it could as well be
one you added with `git remote add` — and a plugin you deleted from the file keeps its directory
(`recipe update <relpath>` records it again). Every entry is resolved before git changes anything,
so a mistake in the file stops the command with the tree as it was.

## Naming what you built

A workspace starts out describing the recipe it was cloned from, which stops being true the
moment you add or prune a plugin:

```sh
mudev recipe set name "MuTMS dev 5.2"
mudev recipe set description "programs + certifications on a patched core"
mudev recipe set description ""            # an empty value clears it
```

One key and one value per call, the way `git config user.name "…"` works. Settable: `name`,
`description`, `contributed_by`. Everything else in the recipe is a record of what mudev actually
did and changes by cloning, adding and pruning — and `based_on_recipe` is provenance, crediting
the recipe this workspace was adapted from, so it is deliberately not editable.

## Committing under a different identity

When `~/.gitconfig` carries one identity and a project needs another, set it for the whole
tree in one go:

```sh
cd /srv/projects/mutms52
mudev git set user.name "Your Name"
mudev git set user.email you@example.org
```

`git set` runs `git config <key> <value>` in every repository in the current directory and
below, so the value lands in each `.git/config` and overrides `~/.gitconfig` there only. It
searches the directory tree rather than reading `.mudev.json`, so it works in any directory and
reaches checkouts nobody recorded; `node_modules` and `vendor` are not searched. Run from a
plugin directory, it touches that plugin and whatever is nested in it.

Nothing is remembered: a plugin added later has no such setting until you run the command
again. A repository git refuses to write to is reported at the end; the others are still set.
The command is meant for identity and similar local settings — authentication stays in git's
own configuration, as described under [Configuration](#configuration).

## Adopting a tree you already have

A tree assembled by hand has the checkouts but no `.mudev.json`, so
mudev does not yet know it as a workspace. `recipe init` reconstructs the live recipe from what
is on disk, and from then on `list`, `status`, `fetch`, `pull` and `recipe export` all work:

```sh
cd /srv/projects/msk52
mudev recipe init
```

It is the reverse of `clone`, and it changes no working tree. It asks git what each checkout is —
its remotes, its branch and tracking ref — and reads each plugin's `version.php` for the
frankenstyle component that names it. Core at the root becomes the `base` block; every other
checkout becomes a flattened plugin entry, identified as `<remote-owner>/<component>` — so a
checkout of `git@github.com:mutms/moodle-tool_mulib.git` is `mutms/tool_mulib`, and one from a
private forge (`git@forge.example:acme/mod_thing.git`) is `acme/mod_thing`, the honest name for a
tree whose code comes from that forge. Those names are mudev's own state keys; adjust them
afterwards with `recipe set` or by editing the file. A checkout with no `origin` remote is
reported and left out rather than recorded under a guess, and init refuses to overwrite an
existing `.mudev.json`.

Once a tree is initialised, you keep it current one checkout at a time with `recipe update`
rather than by re-running init:

```sh
mudev recipe update public/mod/customcert   # a plugin you just cloned in, or moved
mudev recipe update .                        # core
```

The `<relpath>` is the path as `mudev list` prints it (`.` is core). A checkout the record does
not know yet is **adopted** — named and excluded the same way init does one. A checkout it
already records is **refreshed**: only the git identity (remotes, ref, localbranch) is rewritten
to match, so a name you fixed by hand survives and a checkout you moved onto a new branch is
recorded where it now is — which is how a strayed `≠` row in `mudev list` becomes the baseline
again. It changes no working tree, and it never drops an entry: a plugin you deleted is still
`recipe prune`'s to reconcile. (To re-snapshot the *whole* tree at once, delete `.mudev.json` and
run `recipe init` again.)

## Exporting what you built

```sh
mudev recipe export                           # to stdout, so it pipes and diffs
mudev recipe export --file mysite-5.2.yaml    # .yaml or .yml required
mudev recipe export --sort                    # plugins ordered by install path
```

`recipe export` renders `.mudev.json` as recipe YAML, with the schema header that makes an editor
validate and complete it. Every plugin in it is flattened, so it needs no plugin catalogue in
reach and `mudev clone` of the exported file assembles the same tree anywhere — that round trip
is what the command promises, and what its tests check.

It exports what the workspace was *assembled* to be, not what its checkouts are doing at this
moment; for that, use `mudev list`. Writing over an existing file is allowed and reported as
`replaced`, since comments in a hand-written recipe do not survive the trip.

Plugins come out in the order `.mudev.json` records them in. `--sort`
orders them by `relpath` instead — how you look a plugin up in a long recipe, and what makes two
exports of the same plugins diff cleanly however each tree was put together. It changes only what
is written; the workspace's own record keeps its order.

## Packing a deployable tree

```sh
mudev production export /tmp/mysite.tgz      # .tgz or .tar.gz required
```

`production export` packs the committed state of every checkout the live recipe records, at its
real path, into one tarball. Repositories not recorded in `.mudev.json` are left out. The tree
must be clean: uncommitted changes in any recorded checkout stop the run before anything is
built. On Moodle 5.1+ (`public/` layout) it runs
`composer install --no-dev --classmap-authoritative` at the tree root first.

## Releasing

All MuTMS plugins get a new release after each Moodle release. In between, single plugins are
released on their own, so plugins may be on different releases. Every release command takes an
optional path of one release-managed plugin, as recorded in `.mudev.json`; without it, it works
on all of them. With a path, a reason to skip the plugin is an error.

```sh
mudev release set release + public/auth/musaml           # v5.3.2.01 → v5.3.2.01+
# ... develop, write the release notes under [Unreleased], commit ...
mudev release set version today public/auth/musaml
mudev release set release v5.3.2.02 public/auth/musaml   # commit, push MOODLE_503_DEV
mudev release tag public/auth/musaml                     # type 'tag' to confirm
mudev release push public/auth/musaml                    # stable branch, then the tag
```

All release commands work on Moodle 5.3 and later only. A release-managed plugin is one whose
entry carries the recipe's `extra.mudev.release` flavour. Nothing is committed: review the diff
with `mudev status` and commit it yourself.

## Setting the release version

```sh
mudev release set version 2026110553         # 5 November 2026 on Moodle 5.3
mudev release set version today              # today's date + this branch's suffix
mudev release set version today public/auth/musaml
```

`release set version` sets `$plugin->version` in every release-managed plugin and points their
`$plugin->dependencies` on each other at the same version. With a path, only that plugin's version
changes and its dependencies stay as they are.

The version is a real date `YYYYMMDD` followed by the branch suffix, the first and last digit of
`mdlbranch` (503 → `53`); a value with another suffix is rejected. A plugin is skipped, with the
reason shown, when it is not checked out, pinned to a tag or commit, recorded on a branch of
another Moodle version (`MOODLE_503_*` is expected on 503), or checked out on a different branch.
If the new version is lower than any plugin's current one, nothing is written.

## Setting the release

```sh
mudev release set release +                  # each plugin's own release + "+"
mudev release set release v5.3.2.01+         # every plugin must be at v5.3.2.01
mudev release set release v5.3.3.01          # final release
```

`release set release` sets `$plugin->release` and keeps `CHANGELOG.md` in step:

- A development release (`v5.3.2.01+`) adds
  `## [Unreleased](https://github.com/mutms/moodle-<component>/compare/v5.3.2.01...MOODLE_503_DEV)`
  with `- No changes` above the newest entry.
- A final release (`v5.3.2.02`) needs a development release below it and `[Unreleased]` on top of
  the changelog, which becomes
  `## [v5.3.2.02](https://github.com/mutms/moodle-<component>/compare/v5.3.2.01...v5.3.2.02) - <today>`.

Every change is worked out first: if any plugin cannot take the value, nothing is written.

## Publishing the stable branches

```sh
mudev release push [path]
```

For every release-managed plugin, `release push` pushes `MOODLE_XXX_DEV` to `MOODLE_XXX_STABLE` on
`origin`, in the order `.mudev.json` records. Moodle core goes first when its recorded branch ends
in `MOODLE_XXX_DEV`: `patch/mutenancy/MOODLE_503_DEV` is pushed to `patch/mutenancy/MOODLE_503_STABLE`. It checks all of them first: each must be on the
development branch, clean, level with `origin`, and `origin`'s stable branch must be able to
fast-forward. Nothing is fetched: `origin` is as the checkout last saw it, so fetch first if others
push too. Any failure is listed and nothing is pushed. A missing stable branch is created.
Nothing is forced; if a push is rejected the run stops there, leaving earlier plugins pushed.
Every plugin must have the tag of its `$plugin->release`, made by `release tag`, on the commit
being released; the tags are pushed after the branches. With a path, only that plugin is checked and
pushed, and Moodle core is left alone.

## Tagging a release

```sh
mudev release tag [path]  # type 'tag' to confirm
mudev release push [path] # pushes the branches and the tags
```

Each plugin is tagged with its own `$plugin->release` (`v5.3.2.01` on 503). `release tag` looks only
at the local checkouts: each plugin must be on the development branch and clean, declare a final
release (no `+`), and its `CHANGELOG.md` must start with the notes of that release.
One problem anywhere means nothing is tagged, and an existing tag is never moved.

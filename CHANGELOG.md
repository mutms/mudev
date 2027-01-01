# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.5.3] - 2027-01-01

### Changed

- The YAML library is now `go.yaml.in/yaml/v4` instead of the frozen `go.yaml.in/yaml/v3`.

## [0.5.2] - 2027-01-01

### Added

- `release tag [path]` tags each release-managed plugin with its own `$plugin->release`, after
  checking that it is on the development branch, clean, and has release notes for that release on
  top of `CHANGELOG.md`. An existing tag is never moved.
- `release push [path]` pushes `MOODLE_XXX_DEV` to `MOODLE_XXX_STABLE` on `origin`, then the
  release tags; every plugin must have its tag on the commit being released.
- `release set release <vX|vX+|+> [path]` sets `$plugin->release` and opens or closes the
  `[Unreleased]` entry of `CHANGELOG.md`.
- `release set version` takes an optional plugin path, to release one plugin on its own; plugins no
  longer need to share one release and version.

### Changed

- `fetch`, `pull` and `push` visit plugins in the recipe's order, so dependencies listed first are
  pushed first; `list` and `status` still sort by path. `clone` assembles in the recipe's order too,
  with a containing plugin ahead of its subplugins.

## [0.5.1] - 2026-12-14

### Fixed

- `git cache` repositories are readable by other users.

## [0.5.0] - 2026-12-14

### Added

- `git cache [<mirror-url>]`: creates or refreshes bare repositories of Moodle and of every MuTMS
  plugin in `/srv/extra/gitcache`, from GitHub or a mirror. New checkouts borrow objects from it.

### Changed

- `clone` requires the target directory; use `mudev clone <recipe> .` for the current directory.
- `clone` no longer creates, refreshes or uses `/srv/extra/moodle.git`; `MUDEV_MOODLE_MIRROR` is
  replaced by `MUDEV_GIT_CACHE_DIRECTORY` / `--git-cache-dir`.
- Updated Go dependencies
- Switched to the maintained go.yaml.in/yaml/v3

## [0.4.0] - 2026-12-10

### Added

- `list --format=json`: one JSON object per checkout, keyed by column name, for scripts. It
  includes every column unless `--columns` chooses some.
- `git set <key> <value>`: sets a git config value in the local config of every repository in the
  current directory and below, for example a per-project `user.name` and `user.email`.
- `release set version <YYYYMMDDxx|today>`: sets `$plugin->version`, and the dependencies between
  them, in every release-managed plugin; Moodle 5.3 and later only. The value must end with the
  branch suffix (`53` on 503), and a downgrade writes nothing.

### Changed

- Switched to Go 1.27.5

### Removed

- `camp init` command and camp registry listing generation.

## [0.3.0] - 2026-11-04

### Added

- Local Moodle mirror `/srv/extra/moodle.git`: `clone` creates it when `/srv/extra` is writable,
  refreshes it, and links every new Moodle core checkout to it, so workspaces download and store
  only what upstream Moodle does not have. `MUDEV_MOODLE_MIRROR=0` turns it off.

### Removed

- `clone --shallow`, the local mirror is faster and shallow clones are expensive for GitHub.
- `extra.mudev.fetch_order`, still accepted in recipes but ignored; remotes are fetched origin
  first, then alphabetically.

## [0.2.0] - 2026-10-23

### Added

- Added --shallow parameter to clone command
- Added push command: pushes plugin commits to origin, never Moodle core

### Changed

- Switched to Go 1.27.3
- Documentation recommends the `release` recipe edition (one subtree-merged repository at a
  release tag) and no longer describes per-plugin release pinning or release tagging
- README explains how to install mudev outside mpd and uses recipe identifiers that exist

### Fixed

- Added links to mdl-plugins and mdl-recipes repositories
- Fixed the `$id` URL of the recipe JSON schema

## [0.1.0] - 2026-08-17

### Added

- First preview release

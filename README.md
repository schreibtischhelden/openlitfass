# openLitfass

[![CI](https://github.com/schreibtischhelden/openlitfass/actions/workflows/ci.yml/badge.svg)](https://github.com/schreibtischhelden/openlitfass/actions/workflows/ci.yml)
[![CodeQL](https://github.com/schreibtischhelden/openlitfass/actions/workflows/codeql.yml/badge.svg)](https://github.com/schreibtischhelden/openlitfass/actions/workflows/codeql.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/schreibtischhelden/openlitfass/badge)](https://scorecard.dev/viewer/?uri=github.com/schreibtischhelden/openlitfass)

**Your own digital advertising pillar.** · <https://openlitfass.org>

openLitfass is a lightweight, static events calendar that you build for
yourself and can share publicly: for a neighbourhood (*Kiez*), a village, a
club, or event days with many talks and workshops. Events are collected automatically from
RSS feeds, JSON APIs, iCalendar exports, HTML pages, WordPress calendars and
other openLitfass instances, complemented by individual events added by hand. The result is served as a
static website: no database and no API server.

This repository contains the **core**. Each calendar is an **instance** in a
repository of its own, for example
[`weissens.ee`](https://github.com/weissensee/weissens.ee) for
Berlin-Weißensee. An instance contains only configuration, sources and
styling.

More calendars running on openLitfass:

- [hst-mv.de](https://hst-mv.de): events in Stralsund
- [hgw-mv.de](https://hgw-mv.de): events in Greifswald

```
openlitfass (this repository)                   instance repository (e.g. weissens.ee)
  backend/  Go: fetch, build-site, serve        instance.json
  web/      front end (HTML/CSS/JS)             sources/  inbox/  categories.json
  Containerfile ──► ghcr.io image ────────────► update-events.yml (cron)
  example-instance/  template                   site/  (theme, logo)
                                                data/  (generated)
```

## Running `serve`

`serve` is meant to run behind a reverse proxy or CDN (HTTPS, access control,
connection limits per address), not directly on the internet. It logs a
reminder at start-up when it listens on a non-loopback address.

## Documentation

The documentation is at **<https://docs.openlitfass.org>**; its source is in
[schreibtischhelden/openlitfass-docs](https://github.com/schreibtischhelden/openlitfass-docs).

- [Setup](https://docs.openlitfass.org/?page=setup): create an instance, run
  it with Docker or GitHub Actions
- [Sources](https://docs.openlitfass.org/?page=sources),
  [source types](https://docs.openlitfass.org/?page=source-types) and
  [field mapping](https://docs.openlitfass.org/?page=field-mapping)
- [Configuration reference](https://docs.openlitfass.org/?page=configuration):
  `instance.json`, source files, `OL_` variables, commands
- [Troubleshooting](https://docs.openlitfass.org/?page=troubleshooting)
- [Development](https://docs.openlitfass.org/?page=development): checks,
  tests, CI, contributing; [Releases](https://docs.openlitfass.org/?page=releases)

## Quick start (Docker)

```sh
docker build -t openlitfass -f Containerfile .
docker run --rm -v "$PWD/example-instance:/instance" -p 8080:8080 -e OL_FETCH_INTERVAL=0 openlitfass
```

Then open <http://localhost:8080>.

`OL_FETCH_INTERVAL=0` disables fetching, because the example sources are
templates only. Omit it for a real instance; sources are then fetched every
six hours (see [Run as a container](https://docs.openlitfass.org/?page=setup#run-as-a-container)).

Prebuilt images for amd64 and arm64 are published as
`ghcr.io/schreibtischhelden/openlitfass` by
[`.github/workflows/image.yml`](.github/workflows/image.yml). `latest` and
`1.2` / `1.2.3` are releases; `main` and `edge` are the newest, unreleased
build of `main`, and `sha-<commit>` is one exact build of it. Pin a version
(and its digest) for anything that should keep running; see
[Updating](https://docs.openlitfass.org/?page=updating#choosing-an-image-tag).

## Contributing

Checks, tests and CI are described under
[Development](https://docs.openlitfass.org/?page=development). The front end
targets [Baseline Widely available](https://web.dev/baseline); use newer web
features only with feature detection or as an enhancement. Development has no
build step; `build-site` bundles and minifies the scripts for the site (see
[The front end](https://docs.openlitfass.org/?page=architecture#the-front-end)).

### Accessibility checks

The browser tests include an [axe](https://github.com/dequelabs/axe-core) pass
([`e2e/axe.spec.js`](e2e/axe.spec.js)) with the WCAG 2.0, 2.1 and 2.2 level A
and AA rules, on every view in both colour schemes, on Chromium only. Run it
alone with:

```sh
E2E_LANGUAGES=de E2E_ARGS="axe.spec.js" scripts/check.sh e2e
```

A failure lists one line per finding: colour scheme, rule, selector and reason.
The rule is explained at `https://dequeuniversity.com/rules/axe/4.14/<rule>`.
Fix the markup or the CSS. If that is larger or needs a design decision, open an
issue and add one entry (rule, selector, issue number) to `KNOWN` in the spec;
never switch a rule off as a whole. A new view gets a test there.

axe finds only part of the problems. It does not check the keyboard order or
what a screen reader says, and it says nothing about forced colours; other specs
cover focus and forced colours in part, the rest needs a person.

## Licence

Released under the [MIT Licence](LICENSE). The category and filter icons are
taken from [Tabler Icons](https://github.com/tabler/tabler-icons), also under
the MIT Licence; its notice is in
[`web/THIRD-PARTY-NOTICES.txt`](web/THIRD-PARTY-NOTICES.txt), which is
published with every site.

# GitLab to GitHub Repository Migration Tool

This tool can migrate projects from GitLab to repositories on GitHub. It currently supports:

* migrating the git repository with full history
* migrating merge requests and translating them into pull requests, including closed/merged ones
* renaming the `master` branch to `main` along the way

It does not support migrating issues, wikis or any other primitive at this time. PRs welcome! (Although please don't waste your time suggesting swathing changes by an LLM)

Both gitlab.com and GitLab self-hosted are supported, as well as github.com and GitHub Enterprise (latter untested).

## Installing

Download the [latest release](https://github.com/manicminer/gitlab-migrator/releases/latest) for your platform & architecture. Alternatively,

```
go install github.com/manicminer/gitlab-migrator
```

Golang 1.23 was used, you may have luck with earlier releases.

## Usage

_Example Usage_

```
gitlab-migrator -github-user=mytokenuser -gitlab-project=mygitlabuser/myproject -github-repo=mygithubuser/myrepo -migrate-pull-requests
```

Written in Go, this is a cross-platform CLI utility that accepts the following runtime arguments:

```
  -delete-existing-repos
        whether existing repositories should be deleted before migrating
  -github-domain string
        specifies the GitHub domain to use (default "github.com")
  -github-repo string
        the GitHub repository to migrate to
  -github-user string
        specifies the GitHub user to use, who will author any migrated PRs (required)
  -github-writes-per-hour int
        maximum content-creating GitHub API requests per hour; GitHub documents 500 for github.com, higher values are lowered automatically when GitHub rate-limits writes; 0 or less disables the limit (default 500)
  -gitlab-domain string
        specifies the GitLab domain to use (may include a port, e.g. gitlab.example.com:8080) (default "gitlab.com")
  -gitlab-insecure
        when true, skip TLS certificate verification when connecting to the GitLab API
  -gitlab-project string
        the GitLab project to migrate
  -gitlab-scheme string
        specifies the scheme (https or http) to use for the GitLab API (default "https")
  -loop
        continue migrating until canceled
  -max-concurrency int
        how many projects to migrate in parallel (default 4)
  -merge-request-concurrency int
        how many merge requests per project to read from GitLab in parallel; git operations and GitHub writes stay serial (default 4)
  -merge-requests-max-age string
        optional maximum age in days of merge requests to migrate
  -attachments-file string
        with -migrate-attachments: JSON file that records every uploaded attachment so later runs reuse it; keep it between runs, an upload cannot be undone (default "gitlab-migrator-attachments.json")
  -migrate-attachments
        when true, upload the images and videos attached in GitLab merge requests and comments to GitHub as user attachments and link to those; other files, and all files without this flag, get an absolute link to GitLab
  -migrate-closed-merge-requests
        when true, migrate merge requests that were closed without merging; when false, only merged (and open) merge requests are migrated (default true)
  -migrate-pull-requests
        whether pull requests should be migrated
  -no-progress
        disable the live progress bars (they are also disabled when stderr is not a terminal)
  -no-prompt
        skip interactive confirmation prompts (warnings are still printed); useful for non-interactive/automated runs
  -overwrite-diverged-refs
        when true, force-push every GitLab branch and tag even when a branch on GitHub has commits that GitLab lacks or a tag points elsewhere; by default those are left untouched on GitHub and a warning is logged
  -projects-csv string
        specifies the path to a CSV file describing projects to migrate (incompatible with -gitlab-project and -github-repo)
  -rename-master-to-main
        rename master branch to main and update pull requests (incompatible with -rename-trunk-branch)
  -rename-trunk-branch string
        specifies the new trunk branch name (incompatible with -rename-master-to-main)
  -report
        report on primitives to be migrated instead of beginning migration
  -skip-invalid-merge-requests
        when true, will log and skip invalid merge requests instead of raising an error
  -trim-branches-on-github
        when true, will delete branches on GitHub that are no longer present in GitLab; a branch whose tip GitLab does not have (for example a pull request branch created on GitHub) is kept with a warning unless -overwrite-diverged-refs is set
  -version
        output version information
```

## Authentication

For authentication, the `GITLAB_TOKEN` and `GITHUB_TOKEN` environment variables must be populated. You cannot specify tokens as command-line arguments.

Use the `-github-user` argument to specify the GitHub username for whom the authentication token was issued (mandatory). You can also specify this with the `GITHUB_USER` environment variable.

Specify the location of a self-hosted instance of GitLab with the `-gitlab-domain` argument, or a GitHub Enterprise instance with the `-github-domain` argument. The `-gitlab-domain` value may include a port number (for example `gitlab.example.com:8080`).

If your GitLab instance does not serve HTTPS, set `-gitlab-scheme http`. If it uses HTTPS with a self-signed or otherwise untrusted certificate, set `-gitlab-insecure` to skip TLS certificate verification.

Both `-gitlab-scheme http` and `-gitlab-insecure` weaken the security of the connection to GitLab, so the tool prints a warning and asks you to confirm before continuing. Because your token may be exposed in these modes, you should use a temporary token that is not used for anything else, and delete or rotate it immediately after the migration completes. For non-interactive/automated runs, pass `-no-prompt` to skip the confirmation prompt (the warnings are still printed and the tool continues immediately).

## Specify repositories

You can specify an individual GitLab project with the `-gitlab-project` argument, along with the target GitHub repository with the `-github-repo` argument.

Alternatively, you can supply the path to a CSV file with the `-projects-csv` argument, which should contain two columns:

```csv
gitlab-group/gitlab-project-name,github-org-or-user/github-repo-name
```

If the destination repository does not exist, this tool will attempt to create a private repository. If the destination repo already exists, it will be used unless you specify `-delete-existing-repos`

> [!WARNING]  
> To delete existing GitHub repos prior to migrating, pass the `-delete-existing-repos` argument. _This is potentially dangerous, you won't be asked for confirmation!_

## Pull requests

To enable migration of GitLab merge requests to GitHub pull requests (including closed/merged ones!), specify `-migrate-pull-requests`.

Whilst the git repository itself will be migrated verbatim, the pull requests are managed using the GitHub API and typically will be authored by the person supplying the authentication token.

Each pull request, along with every comment, will be prepended with a Markdown table showing the original author and some other metadata that is useful to know.  This is also used to map pull requests and their comments to their counterparts in GitLab and enables the tool to be idempotent.

As a bonus, if your GitLab users add the URL to their GitHub profile in the `Website` field of their GitLab profile, this tool will add a link to their GitHub profile in the markdown header of any PR or comment they originally authored.

This tool also migrates merged/closed merge requests from your GitLab projects. It does this by reconstructing temporary branches in each repo, pushing them to GitHub, creating then closing the pull request, and lastly deleting the temporary branches. Once the tool has completed, you should not have any of these temporary branches in your repo - although GitHub will not garbage collect them immediately such that you can click the `Restore branch` button in any of these PRs.

If you have a large number of merge requests, or projects with a long history spanning many GitLab upgrades, you may wish to specify the `-skip-invalid-merge-requests` argument. This will cause the tool to emit INFO messages for merge requests that it considers invalid, such as those that are still marked as Open but have no source/head branch, or where there is no diff for a closed merge request. Without this option, an error will be logged instead.

By default, both merged merge requests and those that were closed without merging are migrated. If you only want to migrate merged (and open) merge requests, set `-migrate-closed-merge-requests=false` to exclude merge requests that were closed without merging.

The title of each migrated pull request is prefixed to reflect the original state of the merge request on GitLab: `MERGED: ` for merged merge requests and `CLOSED: ` for those closed without merging. In addition, a final comment is added to each migrated pull request describing how the merge request was ultimately resolved on GitLab — whether it was merged or closed without merging, by whom, and when.

Similarly, you can specify a maximum age for merge requests to migrate with the `-merge-requests-max-age` argument, which is useful for 'topping off' projects that are already migrated.

_Example migrated pull request (open)_

![example migrated open pull request](pr-example-open.jpeg)

_Example migrated pull request (closed)_

![example migrated closed pull request](pr-example-closed.jpeg)

## Attachments

GitLab links a file attached to a merge request or comment as `/uploads/<secret>/<file>`, relative to the project, and an image may carry a size block such as `{width=571 height=600}`. Copied as they are, those links point nowhere on GitHub.

The tool always rewrites them to absolute links to the GitLab project. With `-migrate-attachments` it also downloads each image (png, jpg, gif, webp, svg, up to 10 MB) and video (mp4, mov, webm, up to 100 MB) from GitLab and uploads it to GitHub as a user attachment, the same endpoint that `gh ... --attach` uses, which needs write access to the repository and is only available on github.com. The link becomes the `https://github.com/user-attachments/assets/...` URL; an image with a size block becomes an `<img>` tag with that width and height, and a video stands on its own line so that GitHub plays it. Other files, and files that fail to download or upload, keep the absolute GitLab link and a warning is logged.

An upload cannot be undone and gives a new URL each time. Every upload is therefore recorded in `-attachments-file` (default `gitlab-migrator-attachments.json`) and reused on later runs; keep that file, or each run uploads every file again and edits every pull request and comment that has one.

## Renaming the default/trunk branch

As a bonus, this tool can transparently rename the trunk branch on your GitHub repository - enable with the `-rename-trunk-branch` argument. This will also work for any open merge requests as they are translated to pull requests.

## Concurrency

By default, 4 workers will be spawned to migrate up to 4 projects in parallel. You can increase or decrease this with the `-max-concurrency` argument.

Within a project, merge requests are read from GitLab in parallel, while git operations and GitHub writes run serially:

- `-merge-request-concurrency` sets how many merge requests per project are read from GitLab in parallel (default 4).
- `-github-writes-per-hour` sets the maximum content-creating GitHub API requests (POST, PATCH, PUT, DELETE) per hour, across all projects; GitHub documents 500 for github.com, higher values are lowered automatically when GitHub rate-limits writes. A rate-limited write halves the limit (at most once per two minutes, down to 250 per hour); after ten minutes without rate limits the limit is raised again step by step, up to the configured value. When GitHub reports a rate limit, all GitHub API requests pause until it has passed (one minute when GitHub gives no time), and the rate-limited request is sent again after the pause, as often as needed. A rate limit is a wait, never a failure.

GitHub writes are therefore the bottleneck for projects with many merge requests, and more workers will not speed them up.

If GitHub rejects a branch, for example because it contains a file over 100 MB (GH001), the rejected branches are reported and skipped, and the rest of the project is migrated. The server's own message is logged as a warning ("message from git server"). A merge request whose temporary branch is rejected is skipped the same way.

When stderr is a terminal, a live progress bar per project shows the current phase, progress, rate, ETA and elapsed time, with log lines printed above it. Pass `-no-progress` to turn it off; it is off automatically when output is redirected. See [GitHub API docs](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api) for details.

Specify `-loop` to continue migrating projects until canceled. This is useful for daemonizing the migration tool, or automatically restarting when migrating a large number of projects (or a small number of very large projects).

## Logging

This tool is entirely noninteractive and outputs different levels of logs depending on your interest. You can set the `LOG_LEVEL` environment to one of `ERROR`, `WARN`, `INFO`, `DEBUG` or `TRACE` to get more or less verbosity. The default is `INFO`.

## Caching

The tool maintains a thread-safe in-memory cache for certain primitives, in order to help reduce the number of API requests being made. At this time, the following are cached the first time they are encountered, and thereafter retrieved from the cache until the tool is restarted:

- GitHub pull requests
- GitHub issue search results
- GitHub user profiles
- GitLab user profiles

## Idempotence

This tool tries to be idempotent. You can run it over and over and it will patch the GitHub repository, along with its pull requests, to match what you have in GitLab. This should help you migrate a number of projects without enacting a large maintenance window.

A rerun never removes commits from GitHub that GitLab does not have:

- A branch is pushed only when it is new on GitHub or its tip on GitHub is the GitLab tip or an ancestor of it. Otherwise, for example for `main` after pull requests were merged on GitHub, it is left as it is and logged as a warning.
- A tag is pushed only when it is new on GitHub or points at the same object. A tag that is annotated on one side and lightweight on the other is a different object.
- A branch or tag whose tip is not a commit that GitLab can compare is left alone as well.
- `-trim-branches-on-github` keeps a branch that GitLab does not have if its tip is a commit GitLab does not have, for example a pull request branch created on GitHub.
- At the end of a project one warning lists the skipped branches and tags, and each open merge request that uses a skipped branch gets a warning, as its pull request refers to the branch as it is on GitHub. Skipped refs are not errors and do not change the exit status.
- `-overwrite-diverged-refs` restores the forced mirror push: every branch and tag is overwritten and every branch missing in GitLab is trimmed.

The guard decides on a listing of the refs on GitHub and pushes without force, so git compares again against the refs that GitHub advertises for the push itself. A branch or tag that changed on GitHub in between is skipped with the same warning. What remains is the time between that check and the update on the server, which the server checks against the old value as well, so a ref that moves in that moment is reported as rejected by GitHub. With `-overwrite-diverged-refs` there is no such protection.

For pull requests and their comments, the corresponding IDs from GitLab are added to the Markdown header, this is parsed to enable idempotence (see next section).

## Contributing, reporting bugs etc...

Please use GitHub issues & pull requests. This project is licensed under the MIT license.

# Contributing

Thank you for helping with OpenCourseAuthor. This page says what happens to your pull request.

## Before you start

- Pick a free [issue](https://github.com/digitalworkhorse-ai/opencourseauthor/issues), one that nobody is assigned to or working on, and comment there that you take it.
- Open one pull request per issue.
- Test your change and put the commands you ran and their results into the pull request. [Build it yourself](README.md#build-it-yourself) lists what you need. The tests are:

```sh
sh scripts/fetch-h5p.sh   # once, the tests need the H5P files
go test ./ai ./app ./h5p ./lang ./material
```

## Licence

Your contribution is under [AGPL-3.0](LICENSE), like the rest of the project. There is no additional agreement to sign.

## How your change gets in

We develop in a separate working repository and publish to GitHub from there. So your pull request is not merged on GitHub:

1. We read your code.
2. If we take it, we copy it into our working repository.
3. It appears on GitHub with the next version, as part of one commit that contains all changes of that version.
4. After the release we close your pull request.

We name you with your GitHub name in the release notes and as `Co-authored-by` in the commit.

## What we do not take from pull requests

We do not take over changes to `.github/`, `scripts/` or dependencies. If something there needs to change, please open an issue.

## Attachments

Please do not attach confidential files or other people's learning content to issues or pull requests. For an example, make a small exercise of your own without real names.

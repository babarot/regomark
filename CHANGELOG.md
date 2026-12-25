# Changelog

## [v0.7.0](https://github.com/babarot/regomark/compare/v0.6.3...v0.7.0) - 2026-12-25
### Breaking Changes
- Restrict the built-in functions policies may call by @babarot in https://github.com/babarot/regomark/pull/51

## [v0.6.3](https://github.com/babarot/regomark/compare/v0.6.2...v0.6.3) - 2026-12-16
### Bug fixes
- Build with goldmark 1.8.8 by @babarot in https://github.com/babarot/regomark/pull/40

## [v0.6.2](https://github.com/babarot/regomark/compare/v0.6.1...v0.6.2) - 2026-12-16
### Bug fixes
- Read a document that starts with a byte order mark by @babarot in https://github.com/babarot/regomark/pull/35
- Resolve backslash escapes and character references in link targets by @babarot in https://github.com/babarot/regomark/pull/36
- Clean exclude patterns as documents patterns are by @babarot in https://github.com/babarot/regomark/pull/38

## [v0.6.1](https://github.com/babarot/regomark/compare/v0.6.0...v0.6.1) - 2026-12-14
### Bug fixes
- Build with OPA 1.23.2 for the fix of GHSA-3286-9922-cjp3 by @babarot in https://github.com/babarot/regomark/pull/33
- Resolve links through a symbolic link or into a submodule by @babarot in https://github.com/babarot/regomark/pull/34

## [v0.6.0](https://github.com/babarot/regomark/compare/v0.5.0...v0.6.0) - 2026-12-11
### New Features
- Pass the paths of files of any kind to the policies by @babarot in https://github.com/babarot/regomark/pull/29

## [v0.5.0](https://github.com/babarot/regomark/compare/v0.4.0...v0.5.0) - 2026-11-25
### New Features
- Add --format sarif to check by @babarot in https://github.com/babarot/regomark/pull/23

## [v0.4.0](https://github.com/babarot/regomark/compare/v0.3.0...v0.4.0) - 2026-11-19
### New Features
- Parse YAML front matter into the document input by @babarot in https://github.com/babarot/regomark/pull/21
- Allow glob patterns in documents by @babarot in https://github.com/babarot/regomark/pull/22
### Bug fixes
- Start a table that interrupts a paragraph at its header row by @babarot in https://github.com/babarot/regomark/pull/20

## [v0.3.0](https://github.com/babarot/regomark/compare/v0.2.0...v0.3.0) - 2026-11-03
### New Features
- Print violations grouped by file and colored at a terminal by @babarot in https://github.com/babarot/regomark/pull/11
### Improvements
- Print the version only with --version by @babarot in https://github.com/babarot/regomark/pull/14

## [v0.2.0](https://github.com/babarot/regomark/compare/v0.1.1...v0.2.0) - 2026-11-03
### New Features
- Let policies ask questions whose answers only warn can read by @babarot in https://github.com/babarot/regomark/pull/6
- Ask the policies' questions with a command when the user says so by @babarot in https://github.com/babarot/regomark/pull/7
- Answer the policies' questions from a file by @babarot in https://github.com/babarot/regomark/pull/8

## [v0.1.1](https://github.com/babarot/regomark/compare/v0.1.0...v0.1.1) - 2026-11-01
- Answer --version as well as version by @babarot in https://github.com/babarot/regomark/pull/2

## [v0.1.0](https://github.com/babarot/regomark/commits/v0.1.0) - 2026-11-01

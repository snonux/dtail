DTail
=====

![DTail](docs/images/title.png "DTail")

[![License](https://img.shields.io/github/license/mimecast/dtail)](https://www.apache.org/licenses/LICENSE-2.0.html) [![Go Report Card](https://goreportcard.com/badge/github.com/mimecast/dtail)](https://goreportcard.com/report/github.com/mimecast/dtail) [![Hits-of-Code](https://hitsofcode.com/github/mimecast/dtail)](https://www.vbrandl.net/post/2019-05-03_hits-of-code/) ![GitHub issues](https://img.shields.io/github/issues/mimecast/dtail) ![GitHub forks](https://img.shields.io/github/forks/mimecast/dtail) ![GitHub stars](https://img.shields.io/github/stars/mimecast/dtail)

DTail (distributed tail) is a SRE tool written in Go. It follows (tails), cats and greps log files on many machines at once, including gzip and zstd compressed files, and it can run distributed MapReduce aggregations over them.

The server, `dserver`, runs on every machine whose logs you want to read. The clients `dtail` (follow), `dcat` (cat), `dgrep` (grep) and `dmap` (MapReduce) connect to many servers concurrently; `dtailhealth` checks the health of one server.

Clients and servers talk SSH, which handles authentication and encryption. Per-user rules in the server configuration limit which files a user may read, and a `dserver` built with Linux ACL support also checks the user's file system permissions (see the [Installation Guide](docs/installation.md)).

Every client can also read local files without a `dserver` (serverless mode).

![DTail](docs/images/dtail.gif "Example")

What it can do
==============

* **Fast regular expressions:** `dgrep` and `dtail` search with a matcher of their own. It takes the usual Go syntax, such as `'ERROR|WARN'` or `'(?i)failed'`, and there is nothing to turn on. In [measurements](docs/reports/faster-search-2026-12-23.md) on a 100 MB log, such searches ran 11 to 64 times faster than before, mostly about as fast as GNU grep. Remote logs are searched by `dserver`, so upgrade the servers too. See [Fast regular expressions](docs/examples.md#fast-regular-expressions).
* **Time ranges:** `--time 12:30..13:00` makes `dgrep`, `dcat` and `dmap` read only the lines of that time. DTail finds them with a binary search, so this is quick in very large logs too. See [Time Ranges](docs/time-range.md).
* **Interactive mode:** on a terminal, `dtail` shows a status bar and an input row below the output. Type `/WARN` to change the filter or `:query` to switch to a MapReduce query while it runs. See [Interactive mode](docs/interactive-query.md).
* **MapReduce queries:** `dmap` aggregates logs with an SQL-like language. Without a query it opens a query builder that knows the fields of your logs. See the [Query Language](docs/querylanguage.md).

Searching half an hour of a month's log on six servers:

![Time range](docs/images/time-range.gif "dgrep and dmap with --time")

An interactive `dtail`:

![Interactive dtail](docs/images/dtail-interactive.gif "Interactive dtail: filter, query and back")

For more, see the [usage examples](docs/examples.md) or the [DTail post on the Mimecast Engineering Blog](https://medium.com/mimecast-engineering/dtail-the-distributed-log-tail-program-79b8087904bb).

Installation and Usage
======================

* [Quick Start](docs/quickstart.md): install DTail, start a `dserver` and run the first commands
* [Usage Examples](docs/examples.md)
* [DTail Documentation](docs/README.md): all documents

More
====

* [How to contribute](CONTRIBUTING.md)
* [Code of conduct](CODE_OF_CONDUCT.md)
* [Licenses](docs/licenses.md)

Credits
=======

* DTail was created by **Paul Buetow** *<pbuetow@mimecast.com>*
* Thank you to **Vlad-Marian Marian** for creating the DTail (dog) logo.
* The Gopher was generated at https://gopherize.me

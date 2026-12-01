<div align="center">

<img src=".github/assets/hero.svg" width="100%" alt="AgathaVerse Engine"/>

<br/><br/>

<a href="https://github.com/mrifkalagatha/AgathaVerse"><img src="https://img.shields.io/badge/🌌%20SHOWCASE-AgathaVerse-00ff9c?style=for-the-badge&labelColor=0d1117" alt="Showcase"/></a>
&nbsp;
<a href="https://pandoria.web.id"><img src="https://img.shields.io/badge/▶%20LIVE-pandoria.web.id-00d4ff?style=for-the-badge&labelColor=0d1117" alt="Pandoria"/></a>
&nbsp;
<a href="https://agstudio.web.id/kaze/"><img src="https://img.shields.io/badge/📱%20APP-KAZE-ff6b5b?style=for-the-badge&labelColor=0d1117" alt="KAZE"/></a>

<img src="https://img.shields.io/badge/Go-00ADD8?style=flat-square&logo=go&logoColor=white&labelColor=0d1117" alt="Go"/>
<img src="https://img.shields.io/badge/PostgreSQL-4169E1?style=flat-square&logo=postgresql&logoColor=white&labelColor=0d1117" alt="PostgreSQL"/>
<img src="https://img.shields.io/badge/Redis-DC382D?style=flat-square&logo=redis&logoColor=white&labelColor=0d1117" alt="Redis"/>
<img src="https://img.shields.io/badge/Docker-2496ED?style=flat-square&logo=docker&logoColor=white&labelColor=0d1117" alt="Docker"/>
<img src="https://img.shields.io/badge/license-source--available-ff2e88?style=flat-square&labelColor=0d1117" alt="License"/>

</div>

<img src=".github/assets/divider.svg" width="100%" alt=""/>

> [!IMPORTANT]
> This is the **source-available core** of the engine behind **Pandoria** & **KAZE**.
> Third-party media source adapters are **proprietary and excluded** — this build ships a no-op adapter,
> so catalog, accounts, history, subtitles and analytics run, while playback reports *no source available*.
> Viewing is welcome; use, redistribution and derivative works are **not permitted** without written permission. See [LICENSE](LICENSE).

## ◈ &nbsp;Architecture

<div align="center">
  <img src=".github/assets/architecture.svg" width="100%" alt="Viewers → Edge → Engine ⇄ Cache · Storage · Providers"/>
</div>

```text
 delivery/http  ──▶  usecase  ──▶  domain  ◀──  infrastructure
 router · dto        business       entities      cache · repository
 middleware          logic          interfaces    provider adapters
```

<img src=".github/assets/divider.svg" width="100%" alt=""/>

## ◈ &nbsp;What's Inside

<table>
<tr>
<td width="50%" valign="top">

**✅ Included**

- Modular HTTP API — anime, film & drama, novel, auth
- Tiered cache — in-memory L1 + Redis L2
- Metadata adapters for official public APIs
- Subtitle pipeline & translation
- Accounts, sessions, history, bookmarks
- Usage analytics & admin insights
- OpenAPI contract + route/contract tests
- SQL migrations

</td>
<td width="50%" valign="top">

**🔒 Not included**

- Media source adapters (`provider/sources` is a no-op)
- Chapter source adapters (`provider/novel/sources.go` is a no-op)
- Production configuration & secrets
- Deployment tooling & infrastructure details

</td>
</tr>
</table>

<img src=".github/assets/divider.svg" width="100%" alt=""/>

## ◈ &nbsp;Project Tree

```text
.
├── cmd/api/                  entrypoint
├── api/                      OpenAPI, docs & email templates (embedded)
├── internal/
│   ├── app/                  dependency wiring
│   ├── config/               environment configuration
│   ├── domain/               entities & ports
│   ├── usecase/              business logic per realm
│   ├── delivery/http/        router · middleware · handlers · DTOs
│   ├── infrastructure/
│   │   ├── cache/            L1 memory + L2 Redis
│   │   ├── repository/       PostgreSQL (GORM)
│   │   ├── observability/    analytics
│   │   ├── imageopt/         image optimization
│   │   └── provider/         metadata · subtitle · sources (no-op)
│   └── platform/             auth · errors · response · netutil
├── migrations/               SQL migrations
└── tests/                    contract & integration tests
```

<img src=".github/assets/divider.svg" width="100%" alt=""/>

## ◈ &nbsp;Verify

```bash
go build ./...
go vet ./...
go test ./...
```

<br/>

<div align="center">

<img src=".github/assets/footer.svg" width="100%" alt=""/>

<sub>© 2026 AgathaVerse &nbsp;·&nbsp; Source-available, all rights reserved &nbsp;·&nbsp; <a href="LICENSE">License</a></sub>

</div>

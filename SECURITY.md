# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `0.2.x` | Yes |
| `< 0.2.0` | No |

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues.

Use GitHub Security Advisories (**Security → Report a vulnerability**) on this repository to share details privately. Include:
- Affected version and transport (`stdio` or `http`)
- Minimal reproduction steps
- Expected vs. actual impact

## Safe Fuzzing Notice

By default, `--fuzz` only invokes tools annotated with `annotations.readOnlyHint=true` and skips tools marked `destructiveHint=true`. Only pass `--fuzz-unsafe` against isolated test/staging MCP servers.

---

*Política de seguridad (ES): Por favor reporta vulnerabilidades de forma privada usando **Security → Report a vulnerability** en GitHub, nunca en issues públicos. Usa `--fuzz-unsafe` únicamente en entornos de prueba aislados.*

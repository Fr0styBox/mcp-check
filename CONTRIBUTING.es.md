# Contribuir a mcp-check

¡Gracias por contribuir! `mcp-check` es un CLI en Go sin dependencias externas, así que empezar es muy rápido.

## Ejecutar tests

```bash
go vet ./...
go test -v -race ./...
go build -o bin/mcp-check ./cmd/mcp-check
```

## Agregar una regla

1. Elige el siguiente ID disponible en el rango correspondiente dentro de `internal/checks/`:
   - `MCP00x`: transporte, handshake y listado de capacidades (`handshake.go`, `capabilities.go`)
   - `MCP01x`: validación de esquemas y metadatos (`schema.go`, `capabilities.go`)
   - `MCP02x`: auditoría de presupuesto de tokens (`tokens.go`)
   - `MCP03x`: pruebas de fuzzing (`fuzz.go`)
2. Mantén el mensaje claro y agrega un `Hint` accionable.
3. Añade un test unitario (o extiende `testdata/mockserver` + `internal/checks/runner_test.go`).
4. Documenta la regla en `README.md` y `README.es.md`.

## Pull requests

- Mantén los cambios acotados y sin dependencias externas (solo librería estándar de Go).
- Verifica que `go vet ./...` y `go test -race ./...` pasen antes de abrir el PR.

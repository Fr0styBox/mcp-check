#!/usr/bin/env python3
"""Compare mcp-check's heuristic token estimate against tiktoken BPE tokenizers.

Usage (no repo dependencies required):
    uvx --with tiktoken python3 scripts/calibrate-tokens.py
"""

from __future__ import annotations

import json
import math
import os
import subprocess
import tempfile
import sys

try:
    import tiktoken
except ImportError:
    print("error: tiktoken is required. Run with: uvx --with tiktoken python3 scripts/calibrate-tokens.py", file=sys.stderr)
    sys.exit(2)


def get_servers(sandbox: str) -> list[tuple[str, list[str]]]:
    return [
        ("filesystem", ["npx", "-y", "@modelcontextprotocol/server-filesystem", sandbox]),
        ("memory", ["npx", "-y", "@modelcontextprotocol/server-memory"]),
        ("sequential-thinking", ["npx", "-y", "@modelcontextprotocol/server-sequential-thinking"]),
        ("everything", ["npx", "-y", "@modelcontextprotocol/server-everything"]),
        ("fetch", ["uvx", "mcp-server-fetch"]),
        ("time", ["uvx", "mcp-server-time"]),
        ("git", ["uvx", "mcp-server-git", "--repository", sandbox]),
        ("playwright", ["npx", "-y", "@playwright/mcp"]),
        ("context7", ["npx", "-y", "@upstash/context7-mcp"]),
    ]


def fetch_tools(cmd: list[str], timeout_s: int = 45) -> tuple[str, list[dict]]:
    env = os.environ.copy()
    env["NPM_CONFIG_LOGLEVEL"] = "error"
    proc = subprocess.Popen(
        cmd,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        text=True,
        env=env,
    )
    try:
        assert proc.stdin and proc.stdout
        init_req = {
            "jsonrpc": "2.0",
            "id": 1,
            "method": "initialize",
            "params": {
                "protocolVersion": "2024-11-05",
                "capabilities": {},
                "clientInfo": {"name": "mcp-check-calibrate", "version": "1.0.0"},
            },
        }
        proc.stdin.write(json.dumps(init_req) + "\n")
        proc.stdin.flush()

        version = ""
        while True:
            line = proc.stdout.readline()
            if not line:
                raise RuntimeError("EOF before initialize response")
            try:
                msg = json.loads(line)
            except json.JSONDecodeError:
                continue
            if msg.get("id") == 1:
                version = msg.get("result", {}).get("serverInfo", {}).get("version", "")
                break

        proc.stdin.write(json.dumps({"jsonrpc": "2.0", "method": "notifications/initialized", "params": {}}) + "\n")
        proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}}) + "\n")
        proc.stdin.flush()

        while True:
            line = proc.stdout.readline()
            if not line:
                raise RuntimeError("EOF before tools/list response")
            try:
                msg = json.loads(line)
            except json.JSONDecodeError:
                continue
            if msg.get("id") == 2:
                return version, msg.get("result", {}).get("tools", [])
    finally:
        try:
            if proc.stdin:
                proc.stdin.close()
        except OSError:
            pass
        try:
            proc.wait(timeout=3)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait(timeout=3)


def main() -> None:
    enc_o200 = tiktoken.get_encoding("o200k_base")
    enc_cl100 = tiktoken.get_encoding("cl100k_base")

    divisor = float(os.environ.get("DIVISOR", "4.0"))
    print(f"Calibrating with heuristic divisor: {divisor} bytes/token\n")
    print("| Server | Version | Tools | Bytes | `bytes/div` | `o200k_base` | Err vs `o200k` | `cl100k_base` | Err vs `cl100k` | B/tok (`o200k`) | B/tok (`cl100k`) |")
    print("| :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")

    tot_bytes = 0
    tot_est = 0
    tot_o200 = 0
    tot_cl100 = 0
    errs_o200 = []
    errs_cl100 = []

    with tempfile.TemporaryDirectory(prefix="mcp-cal-") as sandbox:
        subprocess.run(["git", "-C", sandbox, "init", "-q"], check=True)
        for name, cmd in get_servers(sandbox):
            try:
                version, tools = fetch_tools(cmd)
            except Exception as exc:
                print(f"| `{name}` | error | 0 | 0 | 0 | 0 | - | 0 | - | - | - | ({exc})")
                continue

            s_bytes = 0
            s_est = 0
            s_o200 = 0
            s_cl100 = 0
            for tool in tools:
                payload = json.dumps(tool, separators=(",", ":"), ensure_ascii=False)
                b_len = len(payload.encode("utf-8"))
                s_bytes += b_len
                s_est += math.ceil(b_len / divisor)
                s_o200 += len(enc_o200.encode(payload))
                s_cl100 += len(enc_cl100.encode(payload))

            err_o = (s_est - s_o200) / s_o200 * 100.0 if s_o200 else 0.0
            err_c = (s_est - s_cl100) / s_cl100 * 100.0 if s_cl100 else 0.0
            errs_o200.append(abs(err_o))
            errs_cl100.append(abs(err_c))
            bpt_o = s_bytes / s_o200 if s_o200 else 0.0
            bpt_c = s_bytes / s_cl100 if s_cl100 else 0.0

            tot_bytes += s_bytes
            tot_est += s_est
            tot_o200 += s_o200
            tot_cl100 += s_cl100

            print(
                f"| `{name}` | `{version}` | {len(tools)} | {s_bytes:,} | {s_est:,} | "
                f"{s_o200:,} | {err_o:+.1f}% | {s_cl100:,} | {err_c:+.1f}% | {bpt_o:.2f} | {bpt_c:.2f} |"
            )

    if tot_o200 and tot_cl100:
        mape_o = sum(errs_o200) / len(errs_o200)
        mape_c = sum(errs_cl100) / len(errs_cl100)
        print(
            f"\n**Totals:** {tot_bytes:,} bytes | heuristic `{tot_est:,}` | "
            f"`o200k_base` `{tot_o200:,}` (MAPE {mape_o:.1f}%, avg {tot_bytes/tot_o200:.2f} B/tok) | "
            f"`cl100k_base` `{tot_cl100:,}` (MAPE {mape_c:.1f}%, avg {tot_bytes/tot_cl100:.2f} B/tok)"
        )


if __name__ == "__main__":
    main()

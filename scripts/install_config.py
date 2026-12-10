#!/usr/bin/env python3
"""Private install/configuration operations only. Never issues MCP requests."""
import argparse
import copy
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys
import tempfile
import tomllib

NAME = 'tg-replicator'


class InstallError(ValueError):
    """A configuration error whose message contains no secret values."""



def atomic(path, data, backup=False):
    path = Path(path)
    path.parent.mkdir(parents=True, mode=0o700, exist_ok=True)
    if path.is_symlink():
        raise InstallError('refusing a symlinked managed file')
    previous = path.read_bytes() if path.exists() else None
    if previous == data:
        path.chmod(0o600)
        return
    if backup and previous is not None:
        fd = os.open(str(path) + '.bak.' + secrets.token_hex(4), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(previous)
    fd, temporary = tempfile.mkstemp(prefix='.install-', dir=path.parent)
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
        os.replace(temporary, path)
    finally:
        Path(temporary).unlink(missing_ok=True)


def settings(path, require_telegram=True):
    path = Path(path).expanduser().absolute()
    if not path.exists():
        state = Path.home() / '.local/share/tg-bot-replicator/mcp-user'
        body = ('TG_API_ID=\nTG_API_HASH=\nMCP_TARGET=\nMCP_ADDR=127.0.0.1:18769\n'
                f'MCP_STATE_DIR={state}\nMCP_TOKEN={secrets.token_urlsafe(32)}\n')
        atomic(path, body.encode())
        raise InstallError(f'created private configuration template at {path}; fill in Telegram API credentials and MCP_TARGET, then rerun')
    info = path.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077:
        raise InstallError('environment file must be a private regular file (0600)')
    values = {}
    allowed = {'TG_API_ID', 'TG_API_HASH', 'MCP_TARGET', 'MCP_ADDR', 'MCP_STATE_DIR', 'MCP_TOKEN'}
    for line in path.read_text().splitlines():
        line = line.strip()
        if not line or line.startswith('#'):
            continue
        key, sep, value = line.partition('=')
        if sep and key in allowed:
            if key in values:
                raise InstallError('duplicate configuration key')
            values[key] = value
    if require_telegram:
        if not values.get('TG_API_ID', '').isdigit() or int(values['TG_API_ID']) <= 0:
            raise InstallError('configure TG_API_ID in the private environment file')
        if not re.fullmatch(r'[0-9a-fA-F]{32}', values.get('TG_API_HASH', '')):
            raise InstallError('configure TG_API_HASH in the private environment file')
        if not re.fullmatch(r'@?[A-Za-z][A-Za-z0-9_]{0,31}', values.get('MCP_TARGET', '')):
            raise InstallError('configure MCP_TARGET in the private environment file')
    token = values.get('MCP_TOKEN', '')
    if len(token) < 32 or any(c.isspace() for c in token):
        raise InstallError('MCP_TOKEN must contain at least 32 non-whitespace characters')
    addr = values.setdefault('MCP_ADDR', '127.0.0.1:18769')
    match = re.fullmatch(r'(\[[^]]+\]|[^:]+):([0-9]+)', addr)
    if not match or not ipaddress.ip_address(match[1].strip('[]')).is_loopback or not 1 <= int(match[2]) <= 65535:
        raise InstallError('MCP_ADDR must be a numeric loopback IP and port')
    if require_telegram and not values.get('MCP_STATE_DIR'):
        raise InstallError('configure an absolute MCP_STATE_DIR in the private environment file')
    state = Path(values['MCP_STATE_DIR']).expanduser() if values.get('MCP_STATE_DIR') else None
    if state is not None and not state.is_absolute():
        raise InstallError('MCP_STATE_DIR must be absolute for service installation')
    if state is not None:
        values['MCP_STATE_DIR'] = str(state)
    # Keep the exact service/client settings synchronized; no shell evaluation.
    return path, values


def codex_config(path, url, token):
    path = Path(path)
    text = path.read_text() if path.exists() else ''
    before = tomllib.loads(text)
    expected = copy.deepcopy(before)
    servers = expected.setdefault('mcp_servers', {})
    if not isinstance(servers, dict):
        raise InstallError('mcp_servers must be a TOML table')
    entry = {'url': url, 'http_headers': {'Authorization': 'Bearer ' + token}}
    servers[NAME] = entry
    # Native Codex uses this table spelling. Validate the whole result before writing.
    start = re.compile(r'^\s*\[\s*mcp_servers\s*\.\s*(?:tg-replicator|"tg-replicator"|\'tg-replicator\')\s*\]\s*(?:#.*)?$')
    own = re.compile(r'^\s*\[\s*mcp_servers\s*\.\s*(?:tg-replicator|"tg-replicator"|\'tg-replicator\')(?:\s*\.|\s*\])')
    lines = text.splitlines(keepends=True)
    first = next((i for i, line in enumerate(lines) if start.match(line.rstrip('\n'))), None)
    if first is not None:
        end = first + 1
        while end < len(lines):
            if re.match(r'^\s*\[', lines[end]) and not own.match(lines[end]):
                break
            end += 1
        text = ''.join(lines[:first] + lines[end:])
    elif NAME in before.get('mcp_servers', {}):
        raise InstallError('existing Codex entry uses an unsupported table form; configuration was not changed')
    block = ('\n[mcp_servers.tg-replicator]\nurl = ' + json.dumps(url) + '\nhttp_headers = { Authorization = ' + json.dumps('Bearer ' + token) + ' }\n')
    result = text.rstrip() + '\n' + block
    if tomllib.loads(result) != expected:
        raise InstallError('Codex configuration verification failed; no changes were written')
    atomic(path, result.encode(), backup=True)


def register(client, url, token):
    if client == 'codex':
        path = Path(os.environ.get('CODEX_HOME', str(Path.home() / '.codex'))) / 'config.toml'
        codex_config(path, url, token)
    else:
        path = Path.home() / '.gemini/config/mcp_config.json'
        value = json.loads(path.read_text()) if path.exists() else {}
        if not isinstance(value, dict) or not isinstance(value.setdefault('mcpServers', {}), dict):
            raise InstallError('invalid AGY MCP configuration')
        value['mcpServers'][NAME] = {'url': url, 'headers': {'Authorization': 'Bearer ' + token}}
        atomic(path, (json.dumps(value, indent=2) + '\n').encode(), backup=True)
    print(f'Registered {NAME} in {path}. Other client settings were preserved.')


def unit(path, project, env):
    path, project = Path(path), Path(project).resolve()
    if any(ord(c) < 32 for c in str(project) + str(env)):
        raise InstallError('service paths must not contain control characters')
    marker = '# Managed by tg-bot-replicator/install.sh\n# Project: ' + str(project) + '\n'
    if path.exists() and not path.read_text().startswith(marker):
        raise InstallError('service file belongs to another installation; choose --service-name or use --reuse')
    def quote(value):
        if any(ord(c) < 32 for c in str(value)):
            raise InstallError('service paths must not contain control characters')
        return '"' + str(value).replace('\\', '\\\\').replace('"', '\\"').replace('%', '%%') + '"'
    data = (marker + '[Unit]\nDescription=Telegram user-account MCP via gotd\nAfter=network-online.target\n'
            'StartLimitIntervalSec=120\nStartLimitBurst=3\n\n[Service]\nType=simple\n'
            f'WorkingDirectory={str(project).replace("%", "%%")}\nEnvironmentFile={str(env).replace("%", "%%")}\n'
            f'ExecStart={quote(project / "bin/tg-mcp")} serve\n'
            'Restart=on-failure\nRestartSec=10\nUMask=0077\nLimitCORE=0\n\n[Install]\nWantedBy=default.target\n')
    atomic(path, data.encode(), backup=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('action', choices=['metadata', 'login', 'register', 'unit'])
    parser.add_argument('--env-file', required=True)
    parser.add_argument('--client', choices=['codex', 'agy'])
    parser.add_argument('--project')
    parser.add_argument('--unit-file')
    parser.add_argument('--connection-only', action='store_true')
    args = parser.parse_args()
    path, values = settings(args.env_file, require_telegram=args.action in {'login', 'unit'} or args.action == 'metadata' and not args.connection_only)
    url = 'http://' + values['MCP_ADDR'] + '/mcp'
    if args.action == 'metadata':
        print(json.dumps({'url': url, 'ready': 'http://' + values['MCP_ADDR'] + '/readyz', 'session': str(Path(values['MCP_STATE_DIR']) / 'session.json') if values.get('MCP_STATE_DIR') else ''}))
    elif args.action == 'register':
        register(args.client, url, values['MCP_TOKEN'])
    elif args.action == 'unit':
        unit(args.unit_file, args.project, path)
    else:
        env = os.environ.copy()
        env.update(values)
        raise SystemExit(subprocess.call([str(Path(args.project) / 'bin/tg-mcp'), 'login'], env=env))


if __name__ == '__main__':
    try:
        main()
    except InstallError as error:
        print(str(error), file=sys.stderr)
        raise SystemExit(2)
    except (ValueError, OSError, tomllib.TOMLDecodeError, json.JSONDecodeError):
        # Config parse failures can include secret-bearing source lines.
        print('Installation configuration failed. Check the private env file, permissions, required values and existing client config. No secret values are printed.', file=sys.stderr)
        raise SystemExit(2)

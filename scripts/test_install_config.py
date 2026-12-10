"""Configuration-only tests; no Telegram or MCP requests."""
import importlib.util
import json
import os
import shutil
import subprocess
from pathlib import Path
import tempfile
import tomllib
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('install_config', Path(__file__).with_name('install_config.py'))
cfg = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cfg)


class InstallConfigTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.token = 'synthetic-private-bearer-' + 'x' * 32
        self.url = 'http://127.0.0.1:18769/mcp'

    def test_codex_preserves_settings_and_replaces_only_selected_server(self):
        path = self.root / 'config.toml'
        before = 'model="example"\n[mcp_servers.other]\ncommand="keep"\n[mcp_servers.tg-replicator]\nurl="http://127.0.0.1:1/mcp"\n[mcp_servers.tg-replicator.http_headers]\nAuthorization="old"\n[features]\nflag=true\n'
        path.write_text(before)
        cfg.codex_config(path, self.url, self.token)
        data = tomllib.loads(path.read_text())
        self.assertEqual(data['model'], 'example')
        self.assertEqual(data['features'], {'flag': True})
        self.assertEqual(data['mcp_servers']['other'], {'command': 'keep'})
        self.assertEqual(data['mcp_servers'][cfg.NAME]['http_headers']['Authorization'], 'Bearer ' + self.token)
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)
        backups = list(self.root.glob('*.bak.*'))
        self.assertEqual(len(backups), 1)
        self.assertEqual(backups[0].read_text(), before)
        cfg.codex_config(path, self.url, self.token)
        self.assertEqual(len(list(self.root.glob('*.bak.*'))), 1)

    def test_codex_ambiguous_inline_entry_is_preserved(self):
        path = self.root / 'config.toml'
        original = 'mcp_servers={tg-replicator={url="old"}}\n'
        path.write_text(original)
        with self.assertRaises(cfg.InstallError):
            cfg.codex_config(path, self.url, self.token)
        self.assertEqual(path.read_text(), original)

    def test_invalid_toml_is_not_overwritten(self):
        path = self.root / 'config.toml'
        path.write_text('broken = [')
        with self.assertRaises(tomllib.TOMLDecodeError):
            cfg.codex_config(path, self.url, self.token)
        self.assertEqual(path.read_text(), 'broken = [')

    def test_codex_respects_current_home(self):
        with patch.dict(os.environ, {'CODEX_HOME': str(self.root / 'codex')}):
            cfg.register('codex', self.url, self.token)
        self.assertTrue((self.root / 'codex/config.toml').is_file())

    def test_agy_preserves_other_servers(self):
        path = self.root / '.gemini/config/mcp_config.json'
        path.parent.mkdir(parents=True)
        path.write_text(json.dumps({'setting': 7, 'mcpServers': {'keep': {'command': 'keep'}}}))
        with patch.object(Path, 'home', return_value=self.root):
            cfg.register('agy', self.url, self.token)
        data = json.loads(path.read_text())
        self.assertEqual(data['setting'], 7)
        self.assertEqual(data['mcpServers']['keep'], {'command': 'keep'})
        self.assertEqual(data['mcpServers'][cfg.NAME]['headers']['Authorization'], 'Bearer ' + self.token)

    def test_template_has_no_existing_telegram_credentials(self):
        path = self.root / 'env'
        with self.assertRaises(cfg.InstallError):
            cfg.settings(path)
        self.assertIn('TG_API_HASH=\n', path.read_text())
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_literal_environment_and_ipv6(self):
        path = self.root / 'env'
        path.write_text('TG_API_ID=1\nTG_API_HASH=' + 'a' * 32 + '\nMCP_TARGET=@ExampleBot\nMCP_ADDR=[::1]:18769\nMCP_STATE_DIR=' + str(self.root) + '\nMCP_TOKEN=' + self.token + '\n')
        path.chmod(0o600)
        _, values = cfg.settings(path)
        self.assertEqual(values['MCP_ADDR'], '[::1]:18769')
        path.chmod(0o644)
        with self.assertRaises(cfg.InstallError):
            cfg.settings(path)

    def test_unit_escapes_spaces_percent_and_refuses_unmanaged(self):
        path = self.root / 'unit.service'
        project = self.root / 'space and %project'
        cfg.unit(path, project, self.root / 'env file')
        data = path.read_text()
        self.assertIn('%%project', data)
        self.assertIn('RestartSec=10', data)
        cfg.unit(path, project, self.root / 'env file')
        path.write_text('unmanaged')
        with self.assertRaises(cfg.InstallError):
            cfg.unit(path, project, self.root / 'env file')

    def test_symlink_config_is_not_followed(self):
        original = self.root / 'original'
        original.write_text('keep')
        link = self.root / 'config'
        link.symlink_to(original)
        with self.assertRaises(cfg.InstallError):
            cfg.atomic(link, b'changed')
        self.assertEqual(original.read_text(), 'keep')


class InstallWorkflowTests(unittest.TestCase):
    """Run the real installer with fake service/build commands in a disposable tree."""

    def fixture(self, root):
        project = root / 'project with spaces'
        (project / 'scripts').mkdir(parents=True)
        source = Path(__file__).resolve().parents[1]
        for name in ['install.sh', 'scripts/install_config.py']:
            shutil.copy2(source / name, project / name)
        binaries = root / 'commands'
        binaries.mkdir()
        stubs = {
            'go': '#!/bin/bash\nwhile (($#)); do if [[ $1 == -o ]]; then shift; printf "#!/bin/sh\\nexit 0\\n" > "$1"; chmod +x "$1"; break; fi; shift; done\n',
            'systemctl': '#!/bin/bash\nprintf "%s\\n" "$*" >> "$TEST_SERVICE_LOG"\nif [[ $* == *enable* ]]; then touch "$TEST_READY"; fi\n',
            'curl': '#!/bin/bash\n[[ -f $TEST_READY ]]\n',
            'codex': '#!/bin/sh\nexit 0\n',
        }
        for name, text in stubs.items():
            path = binaries / name
            path.write_text(text)
            path.chmod(0o700)
        home = root / 'home'
        home.mkdir()
        state = root / 'state'
        state.mkdir()
        (state / 'session.json').write_text('synthetic session, never passed to Telegram')
        envfile = root / 'private.env'
        envfile.write_text('TG_API_ID=1\nTG_API_HASH=' + 'a' * 32 + '\nMCP_TARGET=@ExampleBot\nMCP_ADDR=127.0.0.1:18769\nMCP_STATE_DIR=' + str(state) + '\nMCP_TOKEN=' + 'x' * 40 + '\n')
        envfile.chmod(0o600)
        env = os.environ.copy()
        env.update(HOME=str(home), CODEX_HOME=str(home / '.codex'), PATH=str(binaries) + os.pathsep + os.environ['PATH'], TEST_READY=str(root / 'ready'), TEST_SERVICE_LOG=str(root / 'service.log'))
        return project, home, envfile, env

    def test_managed_service_then_register(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            project, home, envfile, env = self.fixture(root)
            result = subprocess.run(['bash', str(project / 'install.sh'), '--client', 'codex', '--env-file', str(envfile)], env=env, capture_output=True, text=True, timeout=15)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn('Restart codex', result.stdout)
            self.assertNotIn('x' * 40, result.stdout + result.stderr)
            unit = home / '.config/systemd/user/tg-bot-replicator-mcp.service'
            self.assertIn('project with spaces', unit.read_text())
            self.assertIn('enable --now', (root / 'service.log').read_text())
            self.assertTrue((home / '.codex/config.toml').exists())

    def test_reuse_does_not_touch_services(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            project, home, envfile, env = self.fixture(root)
            (root / 'ready').touch()
            result = subprocess.run(['bash', str(project / 'install.sh'), '--client', 'codex', '--reuse', '--env-file', str(envfile)], env=env, capture_output=True, text=True, timeout=15)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertFalse((root / 'service.log').exists())
            self.assertTrue((home / '.codex/config.toml').exists())

    def test_unready_reuse_leaves_client_untouched(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            project, home, envfile, env = self.fixture(root)
            result = subprocess.run(['bash', str(project / 'install.sh'), '--client', 'codex', '--reuse', '--env-file', str(envfile)], env=env, capture_output=True, text=True, timeout=15)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse((home / '.codex/config.toml').exists())
            self.assertFalse((root / 'service.log').exists())


if __name__ == '__main__':
    unittest.main()

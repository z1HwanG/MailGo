#!/usr/bin/env python3
"""CI-only real-service E2E for MailGO on loopback with an isolated PostgreSQL DB.

Runs only in GitHub Actions on CI with explicit loopback PostgreSQL coordinates and an
explicitly built native Go binary. Never contacts external MX/notification endpoints.
"""

import email.policy
import hashlib
import http.cookiejar
import imaplib
import json
import os
import pathlib
import re
import secrets
import shutil
import signal
import smtplib
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from email.message import EmailMessage

REDEC_TEXT = "<redacted>"
EMAIL_RE = re.compile(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}")
PGURL_RE = re.compile(r"postgres(?:ql)?://[^\s\"']+")
DB_NAME_RE = re.compile(r"^mailgo_e2e_[0-9a-f]{16}$")
SAFE_ADDR_RE = re.compile(r"^[a-z0-9][a-z0-9._-]*@[a-z0-9.-]+\.[a-z]{2,}$")

redact_values = []


def register_secret(value):
    if value and len(value) >= 4 and value not in redact_values:
        redact_values.append(value)


def redact(text):
    out = str(text)
    for value in sorted(redact_values, key=len, reverse=True):
        out = out.replace(value, REDEC_TEXT)
    out = PGURL_RE.sub("<database-url>", out)
    return EMAIL_RE.sub("<email>", out)


class OverallDeadline:
    def __init__(self, seconds=480):
        self.start = time.monotonic()
        self.seconds = seconds

    def check(self):
        if time.monotonic() - self.start > self.seconds:
            raise RuntimeError("overall real-service E2E deadline exceeded")


class HttpClient:
    def __init__(self, base_url, admin_token=None):
        self.base_url = base_url
        self.admin_token = admin_token
        self.cookies = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.cookies))

    def request(self, method, path, payload=None, multipart=None, raw=False):
        headers = {"Accept": "application/json"}
        data = None
        if self.admin_token:
            headers["Authorization"] = "Bearer " + self.admin_token
        if method not in ("GET", "HEAD") and path.startswith("/api/"):
            headers["X-Requested-With"] = "XMLHttpRequest"
        if payload is not None:
            data = json.dumps(payload, ensure_ascii=False).encode("utf-8")
            headers["Content-Type"] = "application/json; charset=utf-8"
        elif multipart is not None:
            data, content_type = multipart
            headers["Content-Type"] = content_type
        req = urllib.request.Request(self.base_url + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(req, timeout=30) as resp:
                body = resp.read()
                code = resp.status
        except urllib.error.HTTPError as exc:
            detail = exc.read(4096).decode("utf-8", "replace")
            raise RuntimeError(f"HTTP {method} {path} failed with status {exc.code}: {redact(detail)[:600]}") from None
        except (urllib.error.URLError, TimeoutError, socket.timeout) as exc:
            raise RuntimeError(f"HTTP {method} {path} transport failure: {redact(exc)}") from None
        if code != 200:
            raise RuntimeError(f"HTTP {method} {path} unexpected status {code}")
        if raw:
            return body
        if not body:
            return {}
        return json.loads(body.decode("utf-8"))


def build_multipart(fields, filename, content):
    boundary = "----MailGoE2EBoundary" + secrets.token_hex(12)
    chunks = []
    for name, value in fields.items():
        chunks.append(
            f"--{boundary}\r\nContent-Disposition: form-data; name=\"{name}\"\r\n"
            "Content-Type: text/plain; charset=utf-8\r\n\r\n".encode("utf-8")
            + value.encode("utf-8")
            + b"\r\n"
        )
    header = (
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"attachments\"; "
        f"filename=\"{filename}\"\r\nContent-Type: application/octet-stream\r\n\r\n"
    ).encode("utf-8")
    chunks.append(header + content + b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode("ascii"))
    return b"".join(chunks), f"multipart/form-data; boundary={boundary}"


class HostCheckedIMAP4SSL(imaplib.IMAP4_SSL):
    """IMAP4_SSL that connects to loopback but verifies the DNS SAN hostname explicitly."""

    def __init__(self, host, port, ssl_context, timeout, tls_hostname):
        self._e2e_tls_hostname = tls_hostname
        super().__init__(host, port, ssl_context=ssl_context, timeout=timeout)

    def _create_socket(self, timeout):
        sock = imaplib.IMAP4._create_socket(self, timeout)
        return self.ssl_context.wrap_socket(sock, server_hostname=self._e2e_tls_hostname)


class Runner:
    def __init__(self):
        self.overall = OverallDeadline()
        self.proc = None
        self.log_handle = None
        self.proc_log_path = None
        self.workdir = None
        self.db_name = ""
        self.db_created = False
        self.psql_bin = None
        self.pg_host = None
        self.pg_port = None
        self.pg_user = None
        self.pg_pass = None
        self.user_addresses = []
        self.ports = []
        self.port_keys = ["HTTP_ADDR", "SMTP_ADDR", "SUBMISSION_ADDR", "IMAP_ADDR", "IMAPS_ADDR"]
        self.http_port = None
        self.sub_port = None
        self.imap_port = None
        self.imaps_port = None
        self.admin_token = ""
        self.bootstrap_email = ""
        self.bootstrap_password = ""
        self.user_passwords = {}
        self.cleanups = []

    def assert_safe_environment(self):
        if os.environ.get("GITHUB_ACTIONS") != "true" or os.environ.get("CI", "").lower() not in ("1", "true"):
            raise RuntimeError("refusing real-service E2E outside GitHub Actions CI")
        if os.environ.get("DATABASE_URL") or os.environ.get("ADMIN_TOKEN"):
            raise RuntimeError("refusing ambient DATABASE_URL or ADMIN_TOKEN in E2E environment")
        self.pg_host = os.environ.get("E2E_PG_HOST", "")
        if self.pg_host != "127.0.0.1":
            raise RuntimeError("PostgreSQL host must be exactly 127.0.0.1")
        self.pg_port = int(os.environ.get("E2E_PG_PORT", "0"))
        if self.pg_port != 5432:
            raise RuntimeError("PostgreSQL service port must be the job loopback mapping 5432")
        self.pg_user = os.environ.get("E2E_PG_USER", "")
        self.pg_pass = os.environ.get("E2E_PG_PASSWORD", "")
        if self.pg_user != "postgres" or not self.pg_pass:
            raise RuntimeError("PostgreSQL service credentials must be the job-local postgres user")
        register_secret(self.pg_pass)
        for tool in ("go", "openssl", "psql"):
            if not shutil.which(tool):
                raise RuntimeError(f"required CI runner tool is missing: {tool}")
        self.psql_bin = shutil.which("psql")
        token = secrets.token_hex(8)
        self.db_name = "mailgo_e2e_" + token
        if not DB_NAME_RE.fullmatch(self.db_name) or self.db_name in ("postgres", "mailgo_test"):
            raise RuntimeError("generated database name failed safety validation")
        self.admin_token = secrets.token_hex(24)
        register_secret(self.admin_token)
        self.bootstrap_email = ""

    def psql(self, sql, database=None):
        self.overall.check()
        env = {
            "PATH": os.environ.get("PATH", ""),
            "HOME": os.environ.get("HOME", ""),
            "LC_ALL": "C",
            "PGPASSWORD": self.pg_pass,
            "PGCONNECT_TIMEOUT": "10",
        }
        cmd = [
            self.psql_bin, "-X", "-w", "-q", "-A", "-t", "-v", "ON_ERROR_STOP=1",
            "-h", self.pg_host, "-p", str(self.pg_port), "-U", self.pg_user,
            "-d", database or self.db_name, "-F", "|", "-c", sql,
        ]
        completed = subprocess.run(cmd, env=env, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=30)
        if completed.returncode != 0:
            raise RuntimeError("psql command failed: " + redact(completed.stderr.strip())[:600])
        return completed.stdout.strip()

    def prepare_database(self):
        admin_db = "postgres"
        exists = self.psql(f"SELECT 1 FROM pg_database WHERE datname='{self.db_name}'", admin_db)
        if exists:
            raise RuntimeError("refusing to reuse a pre-existing PostgreSQL database")
        self.psql(f'CREATE DATABASE "{self.db_name}" TEMPLATE template0', admin_db)
        self.db_created = True
        table_count = int(self.psql("SELECT count(*) FROM pg_tables WHERE schemaname='public'") or "0")
        if table_count != 0:
            raise RuntimeError("fresh isolated database was not empty before server startup")

    def make_tls_material(self):
        tls_dir = self.workdir / "tls"
        tls_dir.mkdir(mode=0o700)
        ca_key, ca_pem = tls_dir / "ca.key", tls_dir / "ca.pem"
        srv_key, srv_csr, srv_crt, ext_file = (
            tls_dir / "server.key", tls_dir / "server.csr", tls_dir / "server.crt", tls_dir / "server.ext"
        )
        ext_file.write_text(
            "subjectAltName=DNS:mail.e2e.test,IP:127.0.0.1\n"
            "basicConstraints=CA:FALSE\nextendedKeyUsage=serverAuth\nkeyUsage=digitalSignature,keyEncipherment\n",
            encoding="utf-8",
        )

        def openssl(*args):
            subprocess.run(["openssl", *args], check=True, timeout=40, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

        openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", str(ca_key), "-out", str(ca_pem),
                "-days", "2", "-subj", "/CN=MailGO E2E Temporary CA",
                "-addext", "basicConstraints=critical,CA:TRUE",
                "-addext", "keyUsage=critical,keyCertSign,cRLSign")
        openssl("req", "-new", "-newkey", "rsa:2048", "-nodes", "-keyout", str(srv_key), "-out", str(srv_csr),
                "-subj", "/CN=mail.e2e.test")
        openssl("x509", "-req", "-in", str(srv_csr), "-CA", str(ca_pem), "-CAkey", str(ca_key), "-CAcreateserial",
                "-out", str(srv_crt), "-days", "2", "-extfile", str(ext_file))
        ca_pem.chmod(0o600)
        srv_key.chmod(0o600)
        ctx = ssl.create_default_context(cafile=str(ca_pem))
        if not ctx.check_hostname or ctx.verify_mode != ssl.CERT_REQUIRED:
            raise RuntimeError("TLS client context must enforce certificate and hostname verification")
        return ctx, srv_crt, srv_key

    def choose_ports(self):
        socks = []
        try:
            for _ in range(100):
                if len(socks) == 5:
                    break
                s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
                s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 0)
                s.bind(("127.0.0.1", 0))
                port = s.getsockname()[1]
                if port < 20000 or port > 65535:
                    s.close()
                    continue
                socks.append(s)
            if len(socks) != 5 or len({s.getsockname()[1] for s in socks}) != 5:
                raise RuntimeError("could not reserve five distinct loopback high ports")
            self.ports = [s.getsockname()[1] for s in socks]
        finally:
            for s in socks:
                s.close()
        self.http_port, self.smtp_port, self.sub_port, self.imap_port, self.imaps_port = self.ports

    def start_server(self, binary, tls_crt, tls_key):
        repo = pathlib.Path(__file__).resolve().parents[1]
        build_env = {
            key: os.environ[key]
            for key in ("PATH", "HOME", "USERPROFILE", "GOCACHE", "GOPATH", "GOMODCACHE", "TMPDIR", "TMP", "TEMP", "SystemRoot")
            if key in os.environ
        }
        build_env["CGO_ENABLED"] = "0"
        subprocess.run(["go", "build", "-trimpath", "-o", str(binary), "./cmd/server"], cwd=repo,
                       env=build_env, check=True, timeout=180)

        data_dir = self.workdir / "data"
        maildir_root = data_dir / "maildir"
        backup_dir = data_dir / "backups"
        spool_dir = data_dir / "spool"
        home_dir = self.workdir / "home"
        tmp_dir = self.workdir / "tmp"
        for d in (maildir_root, backup_dir, spool_dir, home_dir, tmp_dir):
            d.mkdir(parents=True, exist_ok=True, mode=0o700)

        domain = self.domain
        self.bootstrap_email = f"boot{self.token}@{domain}"
        self.bootstrap_password = secrets.token_hex(12) + "Aa9"
        register_secret(self.bootstrap_password)
        db_url = f"postgresql://postgres:{self.pg_pass}@127.0.0.1:5432/{self.db_name}?sslmode=disable"
        register_secret(db_url)

        addr_keys = ["HTTP_ADDR", "SMTP_ADDR", "SUBMISSION_ADDR", "IMAP_ADDR", "IMAPS_ADDR"]
        server_env = {
            "PATH": os.environ.get("PATH", ""),
            "HOME": str(home_dir),
            "TMPDIR": str(tmp_dir),
            "TZ": "UTC",
            "LANG": "C.UTF-8",
            "DATABASE_URL": db_url,
            "ADMIN_TOKEN": self.admin_token,
            "ADMIN_ALLOW_IPS": "127.0.0.1/32",
            "TRUSTED_PROXY_CIDRS": "",
            "MAIL_HOSTNAME": "mail.e2e.test",
            "DATA_DIR": str(data_dir),
            "MAILDIR_ROOT": str(maildir_root),
            "BACKUP_DIR": str(backup_dir),
            "TLS_CERT_PATH": str(tls_crt),
            "TLS_KEY_PATH": str(tls_key),
            "BOOTSTRAP_ADMIN_EMAIL": self.bootstrap_email,
            "BOOTSTRAP_ADMIN_PASSWORD": self.bootstrap_password,
            "BACKUP_INTERVAL": "0",
            "BACKUP_ENCRYPTION_KEY": "",
            "BACKUP_UPLOAD_COMMAND": "",
            "OPS_ALERTS_ENABLED": "false",
            "RELAY_HOST": "",
        }
        for key, port in zip(addr_keys, self.ports):
            server_env[key] = f"127.0.0.1:{port}"
        self.data_dir, self.maildir_root, self.spool_dir = data_dir, maildir_root, spool_dir

        self.proc_log_path = self.workdir / "server.log"
        self.log_handle = open(self.proc_log_path, "wb")
        self.proc = subprocess.Popen(
            [str(binary)], cwd=str(self.workdir), env=server_env,
            stdout=self.log_handle, stderr=subprocess.STDOUT, start_new_session=True,
        )
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            self.overall.check()
            if self.proc.poll() is not None:
                raise RuntimeError(f"MailGO exited early during startup with code {self.proc.returncode}")
            self.assert_no_listener_error()
            if self.loopback_ports_listening() and self.http_health_ok():
                break
            time.sleep(0.25)
        else:
            raise RuntimeError("MailGO did not become healthy on all loopback high ports within 60s")

    def server_log_text(self):
        if self.log_handle:
            self.log_handle.flush()
        if not self.proc_log_path or not self.proc_log_path.exists():
            return ""
        return self.proc_log_path.read_text(encoding="utf-8", errors="replace")

    def assert_no_listener_error(self):
        log_text = self.server_log_text()
        for line in log_text.splitlines():
            low = line.lower()
            if "panic:" in low or ("listen" in low and " failed" in low):
                raise RuntimeError("server reported a listener failure or panic: " + redact(line))

    def loopback_ports_listening(self):
        # Linux /proc/net/tcp: local IPv4 address 127.0.0.1 is hex 0100007F; state 0A is LISTEN.
        table = pathlib.Path("/proc/net/tcp")
        if not table.exists():
            raise RuntimeError("Linux /proc/net/tcp unavailable for loopback listener verification")
        bound = {}
        for line in table.read_text(encoding="ascii").splitlines()[1:]:
            cols = line.split()
            if len(cols) < 4 or cols[3] != "0A":
                continue
            hex_ip, hex_port = cols[1].rsplit(":", 1)
            port = int(hex_port, 16)
            if port in self.ports:
                if port in bound and bound[port] != hex_ip:
                    raise RuntimeError(f"port {port} is listening on more than one address")
                bound[port] = hex_ip
        return len(bound) == len(self.ports) and all(bound[p] == "0100007F" for p in self.ports)

    def http_health_ok(self):
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{self.http_port}/healthz", timeout=3) as resp:
                return resp.status == 200 and resp.read() == b"ok"
        except Exception:
            return False

    def token_domain_setup(self):
        self.token = secrets.token_hex(5)
        # RFC 2606 .example domain: never routable or externally resolved by the test.
        self.domain = f"e2e-{self.token}.example"

    def admin_and_users(self):
        base = f"http://127.0.0.1:{self.http_port}"
        boot_client = HttpClient(base)
        login_result = boot_client.request("POST", "/api/login", {
            "email": self.bootstrap_email, "password": self.bootstrap_password,
        })
        if login_result.get("email") != self.bootstrap_email or not login_result.get("is_admin"):
            raise AssertionError("bootstrap admin login did not return expected admin identity")
        if not any(c.name == "session" for c in boot_client.cookies):
            raise AssertionError("bootstrap login did not set a session cookie")
        me = boot_client.request("GET", "/api/me")
        if me.get("email") != self.bootstrap_email or not me.get("is_admin"):
            raise AssertionError("bootstrap /api/me admin verification failed")

        t = self.token
        self.sender = f"alice{t}@{self.domain}"
        self.rcpt1 = f"bob{t}@{self.domain}"
        self.rcpt2 = f"carol{t}@{self.domain}"
        for addr in (self.sender, self.rcpt1, self.rcpt2):
            if not SAFE_ADDR_RE.fullmatch(addr) or not addr.endswith("@" + self.domain):
                raise RuntimeError("refusing non-temporary recipient address")
        self.user_passwords = {}
        for local, addr in (("alice", self.sender), ("bob", self.rcpt1), ("carol", self.rcpt2)):
            pw = secrets.token_hex(12) + "Bb8"
            self.user_passwords[addr] = pw
            register_secret(pw)
            created = boot_client.request("POST", "/api/admin/users", {
                "email": addr, "password": pw, "is_admin": False,
            })
            if created.get("ok") is not True:
                raise AssertionError(f"admin API did not create user role {local}")
        self.user_addresses = list((self.bootstrap_email, self.sender, self.rcpt1, self.rcpt2))

        self.clients = {}
        for addr in (self.sender, self.rcpt1, self.rcpt2):
            client = HttpClient(base)
            got = client.request("POST", "/api/login", {"email": addr, "password": self.user_passwords[addr]})
            if got.get("email") != addr or got.get("is_admin") is not False:
                raise AssertionError("created user Webmail login identity mismatch")
            me = client.request("GET", "/api/me")
            if me.get("email") != addr:
                raise AssertionError("created user /api/me mismatch")
            self.clients[addr] = client
        self.admin_client = HttpClient(base, admin_token=self.admin_token)

    def tls_context_for_peer(self):
        # Rebuild a fresh context from the temporary CA for direct use in protocol clients.
        return ssl.create_default_context(cafile=str(self.workdir / "tls" / "ca.pem"))

    def smtp_submission(self, subject, body_marker, attachment_name, attachment_bytes):
        rcpts = [self.rcpt1, self.rcpt2]
        if any(not a.endswith("@" + self.domain) for a in rcpts):
            raise RuntimeError("refusing SMTP recipients outside the explicit local test domain")
        msg = EmailMessage(policy=email.policy.SMTP)
        msg["From"] = self.sender
        msg["To"] = ", ".join(rcpts)
        msg["Subject"] = subject
        msg["Message-ID"] = f"<smtp-{self.token}@mail.e2e.test>"
        msg.set_content(f"中文正文行一 {body_marker}\r\n第二行保留 UTF-8 内容。\r\n")
        msg.add_attachment(attachment_bytes, maintype="application", subtype="octet-stream", filename=attachment_name)

        tls_ctx = self.tls_context_for_peer()
        smtp = smtplib.SMTP("127.0.0.1", self.sub_port, timeout=30)
        try:
            smtp.ehlo()
            if not smtp.has_extn("starttls"):
                raise AssertionError("submission server did not advertise STARTTLS")
            # smtplib uses _host as TLS server_hostname; connect on loopback but verify DNS SAN.
            smtp._host = "mail.e2e.test"
            code, _ = smtp.starttls(context=tls_ctx)
            if code != 220 or not isinstance(smtp.sock, ssl.SSLSocket):
                raise AssertionError(f"SMTP STARTTLS failed: code={code}")
            peer_cert = smtp.sock.getpeercert()
            if not peer_cert:
                raise AssertionError("SMTP TLS peer certificate was not verified/present")
            smtp.ehlo()
            code, _ = smtp.login(self.sender, self.user_passwords[self.sender])
            if code != 235:
                raise AssertionError(f"SMTP PLAIN auth over STARTTLS failed: {code}")
            refused = smtp.sendmail(self.sender, rcpts, msg.as_bytes(policy=email.policy.SMTP))
            if refused:
                raise AssertionError(f"SMTP submission reported refused recipients: {redact(refused)}")
        finally:
            try:
                smtp.quit()
            except Exception:
                smtp.close()

    def open_imap(self, user):
        ctx = self.tls_context_for_peer()
        imap = HostCheckedIMAP4SSL("127.0.0.1", self.imaps_port, ctx, 30, "mail.e2e.test")
        peer_cert = imap.socket().getpeercert()
        if not peer_cert:
            imap.logout()
            raise AssertionError("IMAPS peer certificate was not verified/present")
        typ, _ = imap.login(user, self.user_passwords[user])
        if typ != "OK":
            imap.logout()
            raise AssertionError("IMAPS LOGIN failed")
        return imap

    @staticmethod
    def select_imap(imap, folder):
        typ, data = imap.select(folder)
        if typ != "OK":
            raise AssertionError(f"IMAP SELECT {folder} failed")
        return int(data[0] or b"0")

    def imap_messages(self, imap, folder):
        count = self.select_imap(imap, folder)
        typ, data = imap.search(None, "ALL")
        if typ != "OK":
            raise AssertionError(f"IMAP SEARCH {folder} failed")
        seqs = data[0].split() if data and data[0] else []
        if len(seqs) != count:
            raise AssertionError(f"IMAP {folder} EXISTS count {count} != SEARCH count {len(seqs)}")
        out = []
        for seq in seqs:
            typ, parts = imap.fetch(seq, "(RFC822)")
            if typ != "OK":
                raise AssertionError(f"IMAP FETCH {seq} failed")
            raws = [p[1] for p in parts if isinstance(p, tuple) and len(p) > 1 and isinstance(p[1], (bytes, bytearray))]
            if not raws:
                raise AssertionError(f"IMAP FETCH {seq} returned no literal message")
            raw = max(raws, key=len)
            out.append((seq, raw, email.message_from_bytes(raw, policy=email.policy.default)))
        return out

    @staticmethod
    def assert_message_payload(msg, subject, marker, expected_name=None, expected_sha=None, expected_size=None):
        if str(msg.get("Subject", "")) != subject:
            raise AssertionError(f"decoded message subject mismatch: got {redact(str(msg.get('Subject', '')))!r}")
        bodies = []
        attachments = []
        for part in msg.walk():
            ctype = part.get_content_type()
            disp = part.get_content_disposition()
            fname = part.get_filename()
            if ctype == "text/plain" and disp != "attachment":
                try:
                    bodies.append(part.get_content())
                except Exception:
                    bodies.append(part.get_payload(decode=True).decode("utf-8", "replace"))
            if fname and (disp == "attachment" or fname.endswith(".bin")):
                data = part.get_payload(decode=True) or b""
                attachments.append((fname, data))
        if marker not in "\n".join(bodies):
            raise AssertionError("expected Chinese/body marker missing from decoded text body")
        if expected_name is not None:
            matches = [data for name, data in attachments if name == expected_name]
            if len(matches) != 1:
                raise AssertionError(f"expected exactly one attachment named {expected_name}, got {len(matches)}")
            data = matches[0]
            if hashlib.sha256(data).hexdigest() != expected_sha or len(data) != expected_size:
                raise AssertionError("attachment byte length or SHA-256 mismatch")

    def poll(self, label, seconds, fn):
        deadline = time.monotonic() + seconds
        last_err = None
        while time.monotonic() < deadline:
            self.overall.check()
            if self.proc is not None and self.proc.poll() is not None:
                raise AssertionError("MailGO process exited during E2E")
            try:
                value = fn()
                if value:
                    return value
            except RuntimeError as exc:
                last_err = exc
            time.sleep(0.25)
        raise AssertionError(f"timed out waiting for {label}" + (f": {last_err}" if last_err else ""))

    def webmail_find(self, client, folder, subject):
        data = client.request("GET", f"/api/messages?folder={urllib.parse.quote(folder)}&limit=100")
        items = data.get("messages", [])
        return [item for item in items if item.get("subject") == subject]

    def verify_webmail_attachment(self, client, item, subject, marker, expected_name, expected_sha, expected_size):
        mid = int(item["id"])
        detail = client.request("GET", f"/api/messages/{mid}")
        if detail.get("subject") != subject or marker not in (detail.get("body") or ""):
            raise AssertionError("Webmail message detail subject/body marker mismatch")
        attachments = detail.get("attachments") or []
        matches = [a for a in attachments if a.get("filename") == expected_name]
        if len(matches) != 1:
            raise AssertionError("Webmail detail missing expected attachment metadata")
        att = matches[0]
        if int(att.get("size", -1)) != expected_size:
            raise AssertionError("Webmail attachment metadata size mismatch")
        raw = client.request("GET", f"/api/messages/{mid}/attachments/{int(att['index'])}", raw=True)
        if hashlib.sha256(raw).hexdigest() != expected_sha or len(raw) != expected_size:
            raise AssertionError("Webmail attachment download bytes do not match SHA-256")

    def run_scenarios(self):
        smtp_subject = f"中文主题_多收件人_{self.token}"
        smtp_marker = f"中文正文标记_{self.token}"
        smtp_file = f"payload-{self.token}.bin"
        smtp_bytes = (b"\x00\xff\x80MailGO-E2E-binary-\n" * (3 * 1024 * 1024))[: (2 * 1024 * 1024 + 54321)]
        smtp_sha = hashlib.sha256(smtp_bytes).hexdigest()

        self.smtp_submission(smtp_subject, smtp_marker, smtp_file, smtp_bytes)
        bob_client = self.clients[self.rcpt1]
        bob_item = self.poll("SMTP message in recipient1 Webmail INBOX", 20,
                             lambda: (self.webmail_find(bob_client, "INBOX", smtp_subject) or [None])[0])
        if len(self.webmail_find(bob_client, "INBOX", smtp_subject)) != 1:
            raise AssertionError("recipient1 Webmail INBOX has duplicate SMTP messages")
        self.verify_webmail_attachment(bob_client, bob_item, smtp_subject, smtp_marker, smtp_file, smtp_sha, len(smtp_bytes))

        bob_imap = self.open_imap(self.rcpt1)
        try:
            found = [m for m in self.imap_messages(bob_imap, "INBOX") if str(m[2].get("Subject", "")) == smtp_subject]
            if len(found) != 1:
                raise AssertionError("recipient1 IMAPS INBOX did not have exactly one SMTP message")
            self.assert_message_payload(found[0][2], smtp_subject, smtp_marker, smtp_file, smtp_sha, len(smtp_bytes))

            # Create Archive via IMAP, MOVE the message, and verify Webmail folder consistency.
            typ, _ = bob_imap.create("Archive")
            if typ != "OK":
                raise AssertionError("IMAP CREATE Archive failed")
            seq = found[0][0]
            typ, uid_data = bob_imap.fetch(seq, "(UID)")
            uid_match = re.search(rb"UID\s+(\d+)", uid_data[0] if uid_data and uid_data[0] else b"")
            if typ != "OK" or not uid_match:
                raise AssertionError("IMAP UID lookup before MOVE failed")
            typ, _ = bob_imap.uid("MOVE", uid_match.group(1), "Archive")
            if typ != "OK":
                raise AssertionError(f"IMAP UID MOVE to Archive failed: {typ}")
            if self.select_imap(bob_imap, "INBOX") != 0 or self.select_imap(bob_imap, "Archive") != 1:
                raise AssertionError("IMAP counts inconsistent after MOVE")
            if self.webmail_find(bob_client, "INBOX", smtp_subject):
                raise AssertionError("Webmail still shows moved message in INBOX")
            moved_web = self.webmail_find(bob_client, "Archive", smtp_subject)
            if len(moved_web) != 1:
                raise AssertionError("Webmail Archive does not show IMAP-moved message")

            # Mark \Deleted and EXPUNGE via IMAP, then verify Webmail and disk/index state.
            archive_msgs = self.imap_messages(bob_imap, "Archive")
            if len(archive_msgs) != 1 or str(archive_msgs[0][2].get("Subject", "")) != smtp_subject:
                raise AssertionError("IMAP Archive message content mismatch after MOVE")
            typ, _ = bob_imap.store(archive_msgs[0][0], "+FLAGS.SILENT", r"(\Deleted)")
            if typ != "OK":
                raise AssertionError("IMAP STORE \\Deleted failed")
            typ, _ = bob_imap.expunge()
            if typ != "OK":
                raise AssertionError(f"IMAP EXPUNGE failed: {typ}")
            if self.select_imap(bob_imap, "Archive") != 0:
                raise AssertionError("IMAP Archive count not zero after EXPUNGE")
            if self.webmail_find(bob_client, "Archive", smtp_subject):
                raise AssertionError("Webmail Archive still shows expunged message")
            self.assert_maildir_db_consistency()
        finally:
            try:
                bob_imap.logout()
            except Exception:
                bob_imap.shutdown()

        # Recipient2 must retain an independent SMTP multi-recipient copy.
        carol_client = self.clients[self.rcpt2]
        if len(self.webmail_find(carol_client, "INBOX", smtp_subject)) != 1:
            raise AssertionError("recipient2 lost independent SMTP local copy")

        # Webmail API send with attachment -> queue drain -> Sent + recipient INBOX + IMAPS.
        web_subject = f"中文网页主题_{self.token}"
        web_marker = f"中文网页正文标记_{self.token}"
        web_file = f"web-attachment-{self.token}.bin"
        web_bytes = (b"\x7fWebMail-E2E-attachment!\x00" * (2 * 1024 * 1024))[: (2 * 1024 * 1024 + 77)]
        web_sha = hashlib.sha256(web_bytes).hexdigest()
        multipart = build_multipart(
            {"to": self.rcpt2, "subject": web_subject, "text": f"网页中文正文 {web_marker}\r\n"},
            web_file, web_bytes,
        )
        sent_resp = self.clients[self.sender].request("POST", "/api/send", multipart=multipart)
        if sent_resp.get("ok") is not True:
            raise AssertionError("Webmail /api/send did not return ok=true")
        if len(self.webmail_find(self.clients[self.sender], "Sent", web_subject)) != 1:
            raise AssertionError("sender Sent does not contain Webmail-sent message")
        if len(self.webmail_find(self.clients[self.sender], "Sent", smtp_subject)) != 1:
            raise AssertionError("sender Sent does not contain SMTP-submitted message")

        web_item = self.poll("Webmail message in recipient2 INBOX", 30,
                             lambda: (self.webmail_find(carol_client, "INBOX", web_subject) or [None])[0])
        if len(self.webmail_find(carol_client, "INBOX", web_subject)) != 1:
            raise AssertionError("recipient2 Webmail INBOX has duplicate Webmail messages")
        self.verify_webmail_attachment(carol_client, web_item, web_subject, web_marker, web_file, web_sha, len(web_bytes))

        carol_imap = self.open_imap(self.rcpt2)
        try:
            smtp_copies = [m for m in self.imap_messages(carol_imap, "INBOX") if str(m[2].get("Subject", "")) == smtp_subject]
            web_copies = [m for m in self.imap_messages(carol_imap, "INBOX") if str(m[2].get("Subject", "")) == web_subject]
            if len(smtp_copies) != 1 or len(web_copies) != 1:
                raise AssertionError("recipient2 IMAPS INBOX counts differ from Webmail")
            self.assert_message_payload(smtp_copies[0][2], smtp_subject, smtp_marker, smtp_file, smtp_sha, len(smtp_bytes))
            self.assert_message_payload(web_copies[0][2], web_subject, web_marker, web_file, web_sha, len(web_bytes))
        finally:
            try:
                carol_imap.logout()
            except Exception:
                carol_imap.shutdown()

        def queue_drained():
            row = self.psql("SELECT count(*) FILTER (WHERE NOT done), "
                            "count(*) FILTER (WHERE done AND outcome IN ('failed','partial')), "
                            "count(*) FILTER (WHERE done AND outcome = 'delivered') FROM outbound_queue")
            vals = [int(x) for x in row.splitlines()[-1].split("|")] if row else [1, 1, 0]
            return vals if vals[0] == 0 and vals[1] == 0 and vals[2] >= 1 else None

        unfinished, failed, delivered = self.poll("outbound queue drained with zero failed jobs", 30, queue_drained)
        if unfinished != 0 or failed != 0 or delivered < 1:
            raise AssertionError(f"unexpected final queue aggregates: {(unfinished, failed, delivered)}")
        qapi = self.admin_client.request("GET", "/api/admin/queue?limit=50")
        stats = qapi.get("stats") or {}
        for key in ("pending", "retrying", "in_progress", "failed", "partial"):
            if int(stats.get(key, -1)) != 0:
                raise AssertionError(f"admin queue API stats.{key} is not zero after drain")
        if int(stats.get("delivered", 0)) < 1:
            raise AssertionError("admin queue API has no completed delivered job")
        # Worker commits the terminal queue result before deleting the spool file, so wait
        # boundedly for cleanup instead of assuming both happen atomically.
        self.poll("outbound spool cleanup", 15, lambda: not [p for p in self.spool_dir.iterdir() if p.is_file() and p.suffix == ".eml"])

        self.assert_maildir_db_consistency()
        self.assert_no_listener_error()
        metrics = self.admin_client.request("GET", "/metrics", raw=True).decode("utf-8", "replace")
        if "mailgo_outbound_queue_metrics_success 1" not in metrics:
            raise AssertionError("protected /metrics did not report healthy queue metrics")

    def assert_maildir_db_consistency(self):
        raw = self.psql("SELECT owner_email, folder, relpath, size_bytes FROM messages ORDER BY owner_email, relpath")
        db_rows = {}
        for line in raw.splitlines():
            owner, folder, rel, size = line.split("|", 3)
            db_rows.setdefault(owner, {})[rel] = int(size)
        for owner in self.user_addresses:
            expected = db_rows.get(owner, {})
            disk = {}
            user_root = self.maildir_root / owner
            for dirpath, dirnames, filenames in os.walk(user_root):
                dirnames[:] = [d for d in dirnames if d != "tmp"]
                for fname in filenames:
                    full = pathlib.Path(dirpath) / fname
                    rel = full.relative_to(user_root).as_posix()
                    disk[rel] = full.stat().st_size
            if set(disk) != set(expected):
                missing = len(set(expected) - set(disk))
                orphan = len(set(disk) - set(expected))
                raise AssertionError(f"Maildir/index path set mismatch for a local user: missing_files={missing} orphan_files={orphan}")
            for rel, size in expected.items():
                if disk[rel] != size:
                    raise AssertionError("Maildir file size differs from messages index size_bytes")
            _ = folder

    def cleanup(self):
        errors = []
        if self.proc is not None:
            try:
                if self.proc.poll() is None:
                    try:
                        os.killpg(self.proc.pid, signal.SIGTERM)
                    except (AttributeError, ProcessLookupError, PermissionError):
                        self.proc.terminate()
                    try:
                        self.proc.wait(timeout=12)
                    except subprocess.TimeoutExpired:
                        try:
                            os.killpg(self.proc.pid, signal.SIGKILL)
                        except (AttributeError, ProcessLookupError, PermissionError):
                            self.proc.kill()
                        self.proc.wait(timeout=10)
            except Exception as exc:
                errors.append("process cleanup failed: " + redact(exc))
            finally:
                if getattr(self, "log_handle", None):
                    self.log_handle.close()
        if self.db_created and self.psql_bin:
            try:
                if not DB_NAME_RE.fullmatch(self.db_name) or self.db_name in ("postgres", "mailgo_test"):
                    raise RuntimeError("unsafe database name during cleanup")
                self.psql(f'DROP DATABASE IF EXISTS "{self.db_name}" WITH (FORCE)', "postgres")
            except Exception as exc:
                errors.append("database cleanup failed: " + redact(exc))
        if self.workdir and self.workdir.exists():
            try:
                shutil.rmtree(self.workdir)
            except Exception as exc:
                errors.append("temp directory cleanup failed: " + redact(exc))
        return errors

    def run(self):
        try:
            self.assert_safe_environment()
            self.token_domain_setup()
            work_base = os.environ.get("RUNNER_TEMP") or None
            self.workdir = pathlib.Path(tempfile.mkdtemp(prefix="mailgo-e2e-", dir=work_base))
            self.workdir.chmod(0o700)
            self.prepare_database()
            tls_ctx, tls_crt, tls_key = self.make_tls_material()
            self.tls_ctx = tls_ctx
            self.choose_ports()
            binary = self.workdir / "mail-server-e2e"
            self.start_server(binary, tls_crt, tls_key)
            self.admin_and_users()
            self.run_scenarios()
            print("REAL_E2E_PASS: bootstrap/admin/users/session, STARTTLS submission, >=2MiB attachment SHA-256, "
                  "IMAPS verify/MOVE/EXPUNGE, Webmail send/download, queue drain, and Maildir/index consistency")
            return 0
        except Exception as exc:
            print("REAL_E2E_FAIL: " + redact(exc), file=sys.stderr)
            log_text = self.server_log_text()
            if log_text:
                lines = [redact(line) for line in log_text.splitlines()[-120:]]
                print("REDACTED_SERVER_LOG_TAIL_BEGIN", file=sys.stderr)
                for line in lines:
                    print(line, file=sys.stderr)
                print("REDACTED_SERVER_LOG_TAIL_END", file=sys.stderr)
            return 1
        finally:
            cleanup_errors = self.cleanup()
            for err in cleanup_errors:
                print("CLEANUP_ERROR: " + err, file=sys.stderr)


if __name__ == "__main__":
    sys.exit(Runner().run())

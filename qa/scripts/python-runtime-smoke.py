import asyncio
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from importlib.metadata import version
import importlib.util
from threading import Thread

from bs4 import BeautifulSoup
from cryptography.hazmat.primitives import hashes
from defusedxml.ElementTree import fromstring as safe_xml_fromstring
import dns.name
import httpx
import jwt
from jsonschema import ValidationError, validate
from lxml import etree
from requests_toolbelt.multipart.encoder import MultipartEncoder
import requests
from tenacity import retry, stop_after_attempt, wait_none
import tldextract
from websockets.asyncio.client import connect as websocket_connect
from websockets.asyncio.server import serve as websocket_serve
import yaml


EXPECTED_VERSIONS = {
    "anyio": "4.16.0",
    "attrs": "26.1.0",
    "beautifulsoup4": "4.15.0",
    "certifi": "2026.11.20",
    "cffi": "2.1.1",
    "charset-normalizer": "3.5.3",
    "cryptography": "51.0.1",
    "defusedxml": "0.7.1",
    "dnspython": "2.9.2",
    "filelock": "4.3.3",
    "h11": "0.16.0",
    "h2": "4.4.1",
    "hpack": "4.2.0",
    "httpcore": "1.0.9",
    "httpx": "0.29.0",
    "hyperframe": "6.1.0",
    "idna": "3.21",
    "jsonschema": "4.26.0",
    "jsonschema-specifications": "2025.9.1",
    "lxml": "6.2.1",
    "pycparser": "3.12",
    "PyJWT": "2.15.1",
    "PyYAML": "6.0.4",
    "referencing": "0.37.0",
    "requests": "2.34.2",
    "requests-file": "3.0.1",
    "requests-toolbelt": "1.0.0",
    "rpds-py": "2026.9.1",
    "soupsieve": "4.1.4",
    "tenacity": "9.2.1",
    "tldextract": "5.4.0",
    "typing_extensions": "4.16.0",
    "urllib3": "2.8.0",
    "websockets": "17.4",
}
HTML = b"<html><head><title>Artex Runtime</title></head><body><a href='/target'>Authorized target</a></body></html>"


class FixtureHandler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(HTML)))
        self.end_headers()
        self.wfile.write(HTML)

    def log_message(self, _format, *_args):
        pass


for distribution, expected in EXPECTED_VERSIONS.items():
    actual = version(distribution)
    assert actual == expected, f"{distribution}: expected {expected}, got {actual}"

server = ThreadingHTTPServer(("127.0.0.1", 0), FixtureHandler)
thread = Thread(target=server.serve_forever, daemon=True)
thread.start()
try:
    response = requests.get(f"http://127.0.0.1:{server.server_port}/", timeout=5)
    response.raise_for_status()
    with httpx.Client(http2=True, timeout=5) as client:
        async_response = client.get(f"http://127.0.0.1:{server.server_port}/")
        async_response.raise_for_status()
finally:
    server.shutdown()
    server.server_close()
    thread.join(timeout=5)

soup = BeautifulSoup(response.text, "lxml")
assert soup.title.string == "Artex Runtime"
assert soup.a["href"] == "/target"

tree = etree.HTML(response.content)
assert tree.xpath("string(//a)") == "Authorized target"

dns_name = dns.name.from_text("api.example.com.")
assert dns_name.labels[:2] == (b"api", b"example")

domain = tldextract.TLDExtract(suffix_list_urls=(), cache_dir=None)("https://api.example.co.uk/path")
assert (domain.subdomain, domain.domain, domain.suffix) == ("api", "example", "co.uk")

document = yaml.safe_load("target:\n  enabled: true\n")
assert document == {"target": {"enabled": True}}
assert safe_xml_fromstring("<root><status>safe</status></root>").findtext("status") == "safe"

attempts = 0


@retry(stop=stop_after_attempt(2), wait=wait_none(), reraise=True)
def retry_once():
    global attempts
    attempts += 1
    if attempts == 1:
        raise RuntimeError("transient fixture failure")
    return "recovered"


assert retry_once() == "recovered"

digest = hashes.Hash(hashes.SHA256())
digest.update(b"artex")
assert len(digest.finalize()) == 32

jwt_secret = "artex-runtime-smoke-secret-32-bytes-minimum"
token = jwt.encode({"scope": "authorized-lab"}, jwt_secret, algorithm="HS256")
assert jwt.decode(token, jwt_secret, algorithms=["HS256"])["scope"] == "authorized-lab"

multipart = MultipartEncoder(fields={"evidence": ("finding.txt", b"verified", "text/plain")})
assert multipart.content_type.startswith("multipart/form-data; boundary=")
assert b"verified" in multipart.to_string()

validate(instance={"severity": "high"}, schema={"type": "object", "required": ["severity"]})
try:
    validate(instance=[], schema={"type": "object"})
except ValidationError:
    pass
else:
    raise AssertionError("jsonschema accepted an invalid document")


async def websocket_smoke():
    async def echo(socket):
        await socket.send(await socket.recv())

    async with websocket_serve(echo, "127.0.0.1", 0) as server:
        port = server.sockets[0].getsockname()[1]
        async with websocket_connect(f"ws://127.0.0.1:{port}") as socket:
            await socket.send("authorized")
            assert await socket.recv() == "authorized"


asyncio.run(websocket_smoke())
assert importlib.util.find_spec("pip") is None, "pip must not be installed in the runtime image"

print("Python web and protocol runtime smoke test: PASS")

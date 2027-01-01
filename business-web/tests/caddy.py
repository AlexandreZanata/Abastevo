#!/usr/bin/env python3
"""Exercise the actual static web Caddyfile in an isolated loopback container."""
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import yaml

ROOT = Path(__file__).resolve().parents[2]


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *_args):
        return None


def run():
    config = Path(os.environ.get("ANPFUEL_TEST_CADDYFILE", ROOT / "infra/caddy/staging-web.Caddyfile"))
    mirror = yaml.safe_load((ROOT / "infra/k8s/staging/web-caddy-configmap.yaml").read_text())
    assert mirror["data"]["Caddyfile"] == config.read_text(), "Kubernetes Caddy mirror drift"
    registry = json.loads((ROOT / "contracts/i18n/locales.json").read_text())
    translated = [locale for locale in registry["locales"] if locale["prefix"] and locale["enabled"]]
    portal_hubs = [locale["prefix"] + "/" + locale["segments"][section]
                   for locale in translated for section in
                   ("precos", "metodologia", "dados", "curiosidades", "consultar", "forum", "fiscalizacao")]
    portal_pages = [hub + "/" for hub in portal_hubs] + [
        "/en/fuel-prices/regular-gasoline/pr/", "/es/precios/pr/foz-do-iguacu/",
        "/en/stations/00000000-0000-4000-8000-000000000001/",
        "/es/estaciones/00000000-0000-4000-8000-000000000001/",
        "/en/enforcement/record/0123456789abcdef01234567/",
        "/es/fiscalizacion/pagina/2/",
        "/en/forum/dados/edicao-44093819/", "/es/foro/dados/",
    ]
    landing_pages = [locale["prefix"] + "/" for locale in translated] + [
        "/en/guides/", "/es/guias/", "/en/how-to/", "/es/como-usar/", "/en/privacy/", "/es/privacidad/",
    ]
    # The reviewed digest already pinned by the staging/production edge.
    image = os.environ.get("ANPFUEL_TEST_CADDY_IMAGE",
                           "caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d")
    name = "enterprise-plat008-caddy-" + str(os.getpid())
    with tempfile.TemporaryDirectory(prefix="empresas-caddy-") as directory, \
            tempfile.TemporaryDirectory(prefix="portal-caddy-") as portal_directory, \
            tempfile.TemporaryDirectory(prefix="earlier-caddy-") as earlier_directory:
        tree = Path(directory)
        portal = Path(portal_directory)
        # Files of releases that are no longer current: hashed landing assets
        # the deploy agent retained, and the portal release before this one.
        earlier = Path(earlier_directory)
        retained_assets, portal_releases = earlier / "retained-assets", earlier / "releases"
        old_release, new_release, partial = "a" * 64, "b" * 64, ".tmp-" + "c" * 64
        old_search = f"dados/busca/{old_release}"
        for relative, body in {
                "retained-assets/assets/styles.0a1b2c3d.css": "earlier landing style",
                "retained-assets/assets/art/scene.0a1b2c3d.webp": "earlier landing picture",
                f"releases/{old_release}/{old_search}/indice.json": "earlier index",
                f"releases/{old_release}/{old_search}/p/n-pos.json": "earlier prefix",
                f"releases/{old_release}/{old_search}/precos/parts/{'1' * 16}-000000.json": "earlier part",
                f"releases/{old_release}/{old_search}/fiscalizacao.json": "earlier official records",
                f"releases/{old_release}/{old_search}/parts/{'1' * 16}-000000.json": "earlier official part",
                f"releases/{old_release}/dados/{old_release}/precos.csv": "earlier download",
                f"releases/{old_release}/dados/v2-{old_release}/precos.csv": "earlier v2 download",
                f"releases/{old_release}/dados/v2-{old_release}/gasolina-frequencia.csv": "earlier frequencies",
                f"releases/{old_release}/dados/v2-{old_release}/manifest.json": "earlier v2 manifest",
                f"releases/{old_release}/dados/v2-{old_release}/fiscalizacao.json": "earlier official records",
                f"releases/{old_release}/consultar/index.html": "earlier page",
                f"releases/{old_release}/postos/retirado/index.html": "earlier page",
                f"releases/{partial}/dados/busca/{'c' * 64}/indice.json": "half-copied index"}.items():
            target = earlier / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(body)
        current_index = portal / f"dados/busca/{new_release}/indice.json"
        current_index.parent.mkdir(parents=True)
        current_index.write_text("current index")
        (portal / "consultar").mkdir()
        (portal / "consultar/index.html").write_text("current page")
        shutil.copytree(ROOT / "business-web/dist", tree / "empresas")
        maps = earlier / "company-map-dist"
        (maps / "empresas").mkdir(parents=True)
        atlas = "streets-" + "e"*64 + ".abmap"
        (maps / "empresas" / atlas).write_bytes(b"ABMAP2\n" + b"x"*3072)
        (tree / "empresas/assets/streets-sample.abmap").write_bytes(b"ABMAP1\n" + b"x" * 2048)
        google = tree / "empresas/google/index.html"
        google.parent.mkdir(exist_ok=True)
        if not google.exists():
            google.write_text("company identity page")
        (tree / "index.html").write_text("Synthetic landing sentinel")
        association = tree / ".well-known" / "apple-app-site-association"
        association.parent.mkdir()
        association.write_text('{"applinks":{"details":[]}}')
        (tree / "revendas").mkdir()
        (tree / "revendas/index.html").write_text("Comparison sentinel" * 100)
        (tree / "404.html").write_text("Synthetic public 404 sentinel")
        (tree / "sitemap.xml").write_text("Synthetic landing sitemap sentinel")
        (tree / "admin/login").mkdir(parents=True)
        (tree / "admin/login/index.html").write_text("Synthetic admin sentinel")
        (tree / "developers/console").mkdir(parents=True)
        (tree / "developers/index.html").write_text("Synthetic developer sentinel")
        (tree / "developers/console/index.html").write_text("Synthetic console sentinel")
        (portal / "portal-manifest.json").write_text("{}")
        (portal / "sitemap.xml").write_text("Synthetic portal sitemap sentinel")
        for root, routes, marker in ((portal, portal_pages, "portal"), (tree, landing_pages, "landing")):
            for route in routes:
                page = root / route.lstrip("/") / "index.html"
                page.parent.mkdir(parents=True, exist_ok=True)
                page.write_text(f"Synthetic {marker} page for {route}")

        subprocess.run(["docker", "run", "--rm", "--network", "none",
                        "-v", str(config) + ":/etc/caddy/Caddyfile:ro", image,
                        "caddy", "validate", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            subprocess.run(["docker", "run", "--rm", "-d", "--name", name, "-p", "127.0.0.1::8080",
                            "-v", str(config) + ":/etc/caddy/Caddyfile:ro",
                            "-v", str(tree) + ":/srv/landing/current:ro",
                            "-v", str(portal) + ":/srv/portal/current:ro",
                            "-v", str(maps) + ":/srv/map-dist:ro",
                            "-v", str(retained_assets) + ":/srv/landing/retained-assets:ro",
                            "-v", str(portal_releases) + ":/srv/portal/releases:ro", image,
                            "caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"],
                           check=True, stdout=subprocess.DEVNULL)
            port = subprocess.check_output(["docker", "port", name, "8080/tcp"], text=True).strip().split(":")[-1]
            origin = "http://127.0.0.1:" + port
            client = urllib.request.build_opener(NoRedirect())

            def request(path, headers=None):
                try:
                    response = client.open(urllib.request.Request(origin + path, headers=headers or {}), timeout=5)
                except urllib.error.HTTPError as error:
                    response = error
                with response:
                    return response.status, response.headers, response.read()

            deadline = time.monotonic() + 15
            while True:
                try:
                    if request("/")[0] == 200:
                        break
                except OSError:
                    pass
                if time.monotonic() > deadline:
                    raise AssertionError("Disposable Caddy did not become ready")
                time.sleep(.1)
            status, headers, _ = request("/revendas/?p=00000000-0000-4000-8000-000000000001")
            assert status == 200 and headers.get("X-Robots-Tag") == "noindex, nofollow"
            assert headers.get("Cache-Control") == "private, no-store" and headers.get("Referrer-Policy") == "no-referrer"
            # The private www virtual host cannot fall back to a landing file
            # or expose pod liveness when the connector is absent.
            for route in ("/", "/readyz", "/empresas/", "/admin/", "/assets/missing.js"):
                assert request(route, {"Host": "www.abastevo.com.br"})[0] == 404, route
            status, headers, body = request("/conectar/", {"Host": "www.abastevo.com.br"})
            assert status == 503 and b"<html" not in body and "no-store" in headers["Cache-Control"]
            status, headers, _ = request("/revendas/")
            assert status == 200 and not headers.get("X-Robots-Tag")
            code, headers, data = request("/empresas/assets/streets-sample.abmap", {"Range": "bytes=0-6"})
            assert code == 206 and headers["Content-Range"] == "bytes 0-6/2055" and data == b"ABMAP1\n"
            code, headers, data = request("/dados/mapa-dist/empresas/" + atlas, {"Range": "bytes=0-6"})
            assert code == 206 and headers["Content-Range"] == "bytes 0-6/3079" and data == b"ABMAP2\n"
            assert "immutable" in headers["Cache-Control"]
            code, headers, _ = request("/empresas")
            assert code == 308 and headers["Location"] == "/empresas/"
            code, headers, _ = request("/empresas/google/")
            assert code == 200 and headers["Cache-Control"] == "no-store"
            policy = headers["Content-Security-Policy"]
            assert "script-src 'self' https://accounts.google.com/gsi/client;" in policy
            assert "frame-src https://accounts.google.com/gsi/;" in policy
            assert "unsafe-" not in policy and "frame-ancestors 'none'" in policy
            for path in ["/empresas/", "/empresas/entrar/", "/empresas/criar/",
                         "/empresas/organizacoes/7b0e2a54-0000-4000-8000-000000000002/",
                         "/empresas/organizacoes/7b0e2a54-0000-4000-8000-000000000002/configuracao/"]:
                for condition in [{}, {"If-None-Match": "*"}, {"If-Modified-Since": "Tue, 01 Jan 2030 00:00:00 GMT"}]:
                    code, headers, raw = request(path, condition)
                    assert code == 200 and b'login-form' in raw, "Known company entry failed"
                    assert headers["Cache-Control"] == "no-store" and not headers.get("ETag"), "Private document cache policy failed"
                    assert not headers.get("Last-Modified"), "No-store company document exposes Last-Modified"
                    assert headers["Referrer-Policy"] == "no-referrer"
                    assert "noindex" in headers["X-Robots-Tag"]
                    assert "base-uri 'none'" in headers["Content-Security-Policy"]
                    assert "accounts.google.com" not in headers["Content-Security-Policy"]
            for route, marker in (("/empresas/ajuda/", b'guide-index'), ("/empresas/verificar/", b'proof-state')):
                code, headers, raw = request(route, {"If-None-Match": "*"})
                assert code == 200 and marker in raw and b'login-form' not in raw
                assert headers["Cache-Control"] == "no-store" and not headers.get("ETag")
                assert headers["Referrer-Policy"] == "no-referrer"
                assert "connect-src 'self'" in headers["Content-Security-Policy"]
                assert "accounts.google.com" not in headers["Content-Security-Policy"]
            for path in ["/empresas/unknown/", "/empresas/assets/missing.js", "/empresas/assets/guide-login.00000000.jpg", "/empresas/organizacoes/foreign/", "/empresas/_headers",
                         "/empresas/criar/unknown/", "/empresas/configuracao/", "/empresas/organizacoes/foreign/configuracao/",
                         "/empresas/organizacoes/7b0e2a54-0000-4000-8000-000000000002/configuracao/unknown/",
                         "/empresas/organizacoes/7b0e2a54-0000-4000-8000-000000000002/configuracao",
                         "/empresas/organizacoes/7B0E2A54-0000-4000-8000-000000000002/configuracao/"]:
                code, headers, raw = request(path)
                assert code == 404 and b'gina n' in raw and headers["Cache-Control"] == "no-store" and not headers.get("ETag"), "Unknown company path became a cacheable success"
                assert not headers.get("Last-Modified"), "No-store company 404 exposes Last-Modified"
            assets = tree / "empresas/assets"
            for asset in [next(assets.glob(pattern)) for pattern in ["main.*.js", "business.*.css", "favicon-mono.*.svg", "fonts/*.woff2",
                                                                 "guide-login.*.jpg", "access.*.png", "lessons.*.json"]]:
                code, headers, _ = request("/empresas/assets/" + asset.relative_to(assets).as_posix())
                assert code == 200 and headers["Cache-Control"] == "public, max-age=31536000, immutable", "Fingerprinted asset lost immutable caching"
            # Unhashed licence texts can change in place, so they revalidate.
            licences = sorted((assets / "fonts").glob("*.txt"))
            assert licences, "Font licence notices missing from the company build"
            for licence in licences:
                code, headers, raw = request("/empresas/assets/fonts/" + licence.name)
                assert code == 200 and raw == licence.read_bytes(), "Font licence notice not served"
                assert headers["Cache-Control"] == "public, max-age=3600, must-revalidate", "Unhashed licence cached as immutable"
            for public in ["/", "/revendas/", *landing_pages]:
                code, headers, _ = request(public)
                assert code == 200 and headers["Cache-Control"] == "public, max-age=3600, must-revalidate, no-transform", public
                assert "script-src 'self';" in headers["Content-Security-Policy"]
            status, headers, body = request("/revendas/", {"Accept-Encoding": "gzip"})
            assert status == 200 and headers.get("Content-Encoding") == "gzip"
            assert headers["Cache-Control"].endswith(", no-transform")
            assert gzip.decompress(body) == b"Comparison sentinel" * 100
            assert request("/")[2] == b"Synthetic landing sentinel"
            code, headers, raw = request("/.well-known/apple-app-site-association")
            assert code == 200 and raw == association.read_bytes()
            assert headers.get_content_type() == "application/json", "AASA requires JSON without a redirect"
            assert request("/admin/login/")[2] == b"Synthetic admin sentinel"
            for path in ["/", "/admin/login/"]:
                _, headers, _ = request(path)
                assert headers["Referrer-Policy"] == "strict-origin-when-cross-origin"
                assert "base-uri 'self'" in headers["Content-Security-Policy"]
                assert "img-src 'self' data:" in headers["Content-Security-Policy"]
            assert request("/v1/org-access/session/read")[0] == 404, "Static tier started proxying the API"
            # Official origin indexing: public pages are indexable, private
            # surfaces stay noindex, robots lists both sitemaps.
            _, headers, _ = request("/")
            assert not headers.get("X-Robots-Tag"), "Public landing still sends X-Robots-Tag"
            _, headers, _ = request("/admin/login/")
            assert headers.get("X-Robots-Tag") == "noindex, nofollow", "Admin panel lost noindex"
            code, _, raw = request("/robots.txt")
            robots = raw.decode()
            robots_source = (ROOT / "landing/static/robots.txt").read_bytes()
            expected_robots = robots_source.replace(b"{{CANONICAL_ORIGIN}}", b"https://abastevo.com.br")
            assert raw == expected_robots, "Served robots does not match the rendered landing source"
            assert code == 200 and "User-agent: *\nAllow: /\n" in robots, "Robots does not allow the public site"
            for rule in ["Disallow: /admin/", "Disallow: /empresas/", "Disallow: /dados/busca/",
                         "User-agent: GPTBot\nDisallow: /\n", "User-agent: ClaudeBot\nDisallow: /\n",
                         "Sitemap: https://abastevo.com.br/sitemap.xml\n",
                         "Sitemap: https://abastevo.com.br/sitemap-portal.xml\n"]:
                assert rule in robots, "Robots rule missing: " + rule
            assert "Disallow: /\n" not in robots.split("User-agent: GPTBot")[0], "Robots still refuses every crawler"
            assert request("/sitemap.xml")[:3:2] == (200, b"Synthetic landing sitemap sentinel"), "Landing sitemap not served"
            assert request("/sitemap-portal.xml")[:3:2] == (200, b"Synthetic portal sitemap sentinel"), "Portal sitemap not served"
            for hub in portal_hubs:
                code, headers, _ = request(hub)
                assert code == 308 and headers["Location"] == hub + "/", f"{hub} did not redirect to the canonical route"
            for route in portal_pages:
                code, headers, raw = request(route)
                assert code == 200 and raw.decode() == f"Synthetic portal page for {route}", route
                assert headers["Cache-Control"] == "public, max-age=0, must-revalidate, no-transform", route
            for route in landing_pages:
                assert request(route)[:3:2] == (200, f"Synthetic landing page for {route}".encode()), route
            for route in ["/en/fuel-prices/missing/", "/es/precios/missing/", "/en/stations/", "/es/fiscalizacion/missing/", "/es/forum/", "/en/consultar/"]:
                assert request(route)[0] == 404, route
            # A shared cache keeps public pages for minutes, survives an origin
            # failure with them, and never learns to keep anything else.
            edge_ttl = "Cloudflare-CDN-Cache-Control"
            for route, expected in (
                    ("/", "public, max-age=300, stale-while-revalidate=600, stale-if-error=86400"),
                    ("/revendas/", "public, max-age=300, stale-while-revalidate=600, stale-if-error=86400"),
                    ("/en/guides/", "public, max-age=300, stale-while-revalidate=600, stale-if-error=86400"),
                    ("/en/fuel-prices/regular-gasoline/pr/", "public, max-age=300, stale-while-revalidate=600, stale-if-error=86400"),
                    ("/sitemap-portal.xml", "public, max-age=300, stale-while-revalidate=600, stale-if-error=86400"),
                    ("/es/foro/dados/", "public, max-age=60, stale-while-revalidate=60, stale-if-error=600"),
                    ("/en/forum/dados/edicao-44093819/", "public, max-age=60, stale-while-revalidate=60, stale-if-error=600")):
                code, headers, _ = request(route)
                assert code == 200 and headers.get_all(edge_ttl) == [expected], f"{route}: {headers.get_all(edge_ttl)}"
            _, headers, _ = request("/revendas/")
            code, headers, _ = request("/revendas/", {"If-None-Match": headers["ETag"]})
            assert code == 304 and headers.get(edge_ttl), "A revalidated page loses its edge lifetime"
            for route in ("/revendas/?p=00000000-0000-4000-8000-000000000001", "/empresas/", "/empresas/entrar/",
                          "/admin/login/", "/developers/", "/developers/console/", "/missing/", "/en/forum/missing/",
                          "/portal-manifest.json", f"/dados/busca/{new_release}/indice.json", "/assets/styles.0a1b2c3d.css"):
                assert not request(route)[1].get(edge_ttl), f"{route} offers itself to a shared cache"
            assert request("/sitemap-portal.xml")[1]["Cache-Control"] == "public, max-age=3600, must-revalidate"
            assert request("/developers/")[1]["Cache-Control"].startswith("public, max-age=3600, must-revalidate")
            assert request("/developers/console/")[1].get_all("Cache-Control") == ["no-store"]
            immutable = "public, max-age=31536000, immutable"
            for route, expected in (
                    ("/assets/styles.0a1b2c3d.css", b"earlier landing style"),
                    ("/assets/art/scene.0a1b2c3d.webp", b"earlier landing picture"),
                    (f"/dados/busca/{new_release}/indice.json", b"current index"),
                    (f"/{old_search}/indice.json", b"earlier index"),
                    (f"/{old_search}/p/n-pos.json", b"earlier prefix"),
                    (f"/{old_search}/precos/parts/{'1' * 16}-000000.json", b"earlier part")):
                code, headers, raw = request(route)
                assert (code, raw) == (200, expected), f"{route}: {code} {raw[:80]!r}"
                assert headers["Cache-Control"] == immutable, route
            assert request(f"/dados/{old_release}/precos.csv")[:3:2] == (200, b"earlier download")
            for download, body in (("precos.csv", b"earlier v2 download"),
                                   ("gasolina-frequencia.csv", b"earlier frequencies"),
                                   ("manifest.json", b"earlier v2 manifest")):
                assert request(f"/dados/v2-{old_release}/{download}")[:3:2] == (200, body), download
            # Withdrawn official records, half-copied releases and pages of an
            # earlier release never come back.
            for route in ("/assets/styles.ffffffff.css", f"/{old_search}/fiscalizacao.json",
                          f"/dados/v2-{old_release}/fiscalizacao.json",
                          f"/{old_search}/parts/{'1' * 16}-000000.json", f"/dados/busca/{'c' * 64}/indice.json",
                          f"/dados/busca/{'d' * 64}/indice.json", "/postos/retirado/",
                          "/dados/busca/*/indice.json"):
                code, headers, _ = request(route)
                assert code == 404 and headers["Cache-Control"] == "no-cache", f"{route}: {code}"
            assert request(f"/dados/busca/{old_release}/..%2f..%2f..%2fconsultar/")[2] == b"current page"
            # A withdrawn portal has no current release: nothing older answers.
            (portal / "consultar/index.html").unlink()
            assert request(f"/{old_search}/indice.json")[0] == 404, "A withdrawn portal still serves search files"
            print("PASS: Caddy earlier hashed assets and search files, without withdrawn records")
            # A server that never published a portal, such as the second one after
            # the loss of the first: "try again soon", because a 404 tells search
            # engines to drop the page and the CDN to replace its good copy.
            for item in portal.iterdir():
                shutil.rmtree(item) if item.is_dir() else item.unlink()
            generated = ["/consultar/", "/precos/", "/postos/x/", "/forum/", "/fiscalizacao/", "/sitemap-portal.xml",
                         f"/{old_search}/indice.json", *portal_pages]
            for route in generated:
                code, headers, raw = request(route)
                assert code == 503 and headers["Retry-After"] == "300", f"{route}: {code}"
                assert headers["Cache-Control"] == "no-store" and not headers.get(edge_ttl), f"{route} could be stored"
                assert headers["Content-Security-Policy"] and "alguns minutos" in raw.decode(), route
            for route, expected in (("/", 200), ("/robots.txt", 200), ("/sitemap.xml", 200), ("/revendas/", 200), ("/empresas/entrar/", 200),
                                    ("/assets/styles.0a1b2c3d.css", 200), ("/precos", 308), ("/missing/", 404), ("/dados/mapa/x", 404)):
                assert request(route)[0] == expected, f"{route} depends on the portal"
            # A withdrawal leaves the publisher's state behind and must win: gone.
            subprocess.run(["docker", "exec", name, "touch", "/srv/portal/state.json"], check=True)
            for route in generated:
                assert request(route)[0] == 404, f"{route} is withdrawn, not late"
            print("PASS: Caddy asks for a new visit while no portal was published yet, and not after a withdrawal")
            print("PASS: Caddy localized portal routing and canonical redirects")
            print("PASS: Caddy company entry, canonical deep links, private cache/conditional rules without validators, fingerprinted-only immutable assets, revalidated licences, real 404s, public/admin separation, official-origin indexing with private noindex")
        finally:
            subprocess.run(["docker", "rm", "-f", name], check=False, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


if __name__ == "__main__":
    run()

"""Validate synthetic Sorriso documents against the pinned public SVRS package."""

import argparse
import hashlib
import http.client
import io
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

from synthetic import MODELS, Invalid, controls, fixture, guard

HOST = "dfe-portal.svrs.rs.gov.br"
REQUEST = "/NFE/DownloadArquivoEstatico/?sistema=NFE&tipoArquivo=2&nomeArquivo=PL_010i_v1.02.zip"
SIZE = 74509
SHA256 = "47816c411efac8b585e98d2f7526e9ccf30c96aa4824599f3684270adaf5f25b"
PREFIX = "PL_010i_v1.02/NFe/"
MEMBERS = (
    "nfe_v4.00.xsd",
    "leiauteNFe_v4.00.xsd",
    "tiposBasico_v4.00.xsd",
    "DFeTiposBasicos_v1.00.xsd",
    "xmldsig-core-schema_v1.01.xsd",
)
MAX_MEMBER = 512 * 1024


def bounded(source):
    raw = source.read(SIZE + 1)
    if len(raw) != SIZE:
        raise Invalid("unexpected archive length")
    return raw


def download():
    # Direct HTTPS with system trust. No redirects, credentials or URL input.
    connection = http.client.HTTPSConnection(HOST, timeout=20)
    try:
        connection.request("GET", REQUEST, headers={"Accept-Encoding": "identity"})
        response = connection.getresponse()
        if response.status != 200 or response.getheader("Content-Encoding") not in (
            None,
            "identity",
        ):
            raise Invalid("unexpected response from the SVRS package endpoint")
        return bounded(response)
    finally:
        connection.close()


def local(path):
    if not path.is_file() or path.stat().st_size != SIZE:
        raise Invalid("a regular file matching the pinned size is required")
    with path.open("rb") as stream:
        return bounded(stream)


def extract(archive, directory):
    # The hash must match before even the central directory is interpreted.
    if len(archive) != SIZE or hashlib.sha256(archive).hexdigest() != SHA256:
        raise Invalid("package drift, review the official release before repinning")
    with zipfile.ZipFile(io.BytesIO(archive)) as package:
        names = package.namelist()
        for name in MEMBERS:
            entry = PREFIX + name
            if names.count(entry) != 1:
                raise Invalid("missing or ambiguous XSD")
            with package.open(entry) as stream:
                data = stream.read(MAX_MEMBER + 1)
            if not 0 < len(data) <= MAX_MEMBER:
                raise Invalid("empty or oversized XSD")
            # Never construct an output path from archive data.
            (directory / name).write_bytes(data)
    return directory / MEMBERS[0]


def expect(schema, document, *, valid):
    run = subprocess.run(
        ["xmllint", "--nonet", "--nocatalogs", "--noout", "--schema", str(schema), "-"],
        input=document,
        capture_output=True,
        timeout=10,
        check=False,
    )
    # Only a schema validity failure counts as a passing negative check.
    # Malformed XML, an unreadable import or a broken tool fail the run.
    if run.returncode != (0 if valid else 3):
        raise Invalid(f"unexpected validator result {run.returncode}")


def verify(archive):
    with tempfile.TemporaryDirectory(prefix="abastevo-nfe-") as scratch:
        schema = extract(archive, Path(scratch))
        for model in MODELS:
            doc = fixture(model)
            guard(doc, model)
            cases = controls(doc, model)
            for name, xml in {"positive": doc, **cases}.items():
                try:
                    expect(schema, xml, valid=name == "positive")
                except Invalid as exc:
                    raise Invalid(f"model {model}, {name}, {exc}") from exc
            print(
                f"Model {model} passed one positive and {len(cases)} negative XSD checks"
            )
    print(f"PL 010i v1.02 SHA-256 {SHA256}")
    print("Synthetic schema evidence only. No tax document was sent or authorized.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument(
        "--download", action="store_true", help="fetch the pinned public ZIP in memory"
    )
    source.add_argument(
        "--archive", type=Path, help="verify a local copy of the pinned ZIP offline"
    )
    args = parser.parse_args()
    try:
        verify(download() if args.download else local(args.archive))
    except (
        Invalid,
        OSError,
        http.client.HTTPException,
        zipfile.BadZipFile,
        subprocess.TimeoutExpired,
    ) as exc:
        print(f"Verification failed ({exc})", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())

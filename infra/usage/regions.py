#!/usr/bin/env python3
"""Reduce DB-IP City Lite CSV to gzip ranges of Brazilian states only.

Adapted from https://db-ip.com/ under https://creativecommons.org/licenses/by/4.0/.
No visitor information is needed to build the local range index.
"""
import csv
import gzip
import ipaddress
import sys
import unicodedata

STATES = dict(zip("AC AL AP AM BA CE DF ES GO MA MT MS MG PA PB PR PE PI RJ RN RS RO RR SC SP SE TO".split(),
                  "Acre|Alagoas|Amapa|Amazonas|Bahia|Ceara|Distrito Federal|Espirito Santo|Goias|Maranhao|Mato Grosso|Mato Grosso do Sul|Minas Gerais|Para|Paraiba|Parana|Pernambuco|Piaui|Rio de Janeiro|Rio Grande do Norte|Rio Grande do Sul|Rondonia|Roraima|Santa Catarina|Sao Paulo|Sergipe|Tocantins".split("|"), strict=True))
CODES = {name.lower(): code for code, name in STATES.items()}
CODES["federal district"] = "DF"


def reduce_rows(rows):
    last = None
    for row in rows:
        if row[3] != 'BR':
            continue
        name = unicodedata.normalize('NFKD', row[4]).encode('ascii', 'ignore').decode().lower()
        state = CODES.get(name)
        if not state:
            continue
        start, end = map(ipaddress.ip_address, row[:2])
        if start > end:
            raise ValueError("inverted IP range")
        if last:
            a, b, uf = last
            if (start.version, int(start)) <= (b.version, int(b)):
                raise ValueError("overlapping or unsorted ranges")
            if start.version == b.version and state == uf and int(start) == int(b) + 1:
                last = (a, end, uf)
                continue
            yield last
        last = (start, end, state)
    if last:
        yield last


if __name__ == '__main__':
    with gzip.open(sys.argv[1], 'rt', encoding='utf-8') as source:
        ranges = list(reduce_rows(csv.reader(source)))
    if {state for _, _, state in ranges} != STATES.keys():
        raise SystemExit('missing state in source')
    with gzip.open(sys.argv[2], 'wt', encoding='ascii') as target:
        for start, end, state in ranges:
            target.write(f'{start} {end} {state}\n')
    print(f'{len(ranges)} reduced Brazilian ranges')

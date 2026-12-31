// Directory facts of one station. Rendered with textContent only.

import { ApiError, errorMessage, type AdminApi } from './api.js';
import { isUuid } from './validators.js';

export const STATIONS_PATH = '/admin/stations/';
const ADDRESS_SOURCE_LABELS = new Map([
  ['anp', 'ANP (anp)'],
  ['rfb', 'Receita Federal (rfb)'],
  ['osm', 'OpenStreetMap (osm)'],
  ['cnefe', 'CNEFE (cnefe)'],
  ['municipality', 'Município (municipality)'],
]);

function node<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (found === null) throw new Error(`missing element #${id}`);
  return found as T;
}

export class StationLookup {
  private generation = 0;

  constructor(private readonly api: AdminApi) {
    node<HTMLFormElement>('station-lookup').addEventListener('submit', (event) => {
      event.preventDefault();
      if (!this.api.hasSession() || window.location.pathname !== STATIONS_PATH) return;
      const ticket = ++this.generation;
      this.clear();
      const id = node<HTMLInputElement>('station-id').value.trim().toLowerCase();
      if (!isUuid(id)) {
        node('station-error').textContent = 'Informe um UUID de posto válido.';
        return;
      }
      const status = node<HTMLElement>('station-status');
      status.textContent = 'Consultando posto…';
      void (async () => {
        try {
          const facts = await this.api.stationFacts(id);
          if (ticket !== this.generation) return;
          if (facts.station_id !== id || typeof facts.display_name !== 'string' || facts.display_name.trim() === '') {
            node('station-error').textContent = 'Resposta inválida do diretório.';
            return;
          }
          node<HTMLElement>('station-display-name').textContent = facts.display_name;
          node<HTMLElement>('station-legal-name').textContent =
            typeof facts.legal_name === 'string' && facts.legal_name.trim() !== '' ? facts.legal_name : 'Não informada';
          node<HTMLElement>('station-address-source').textContent =
            ADDRESS_SOURCE_LABELS.get(facts.address_source ?? '') ?? 'Não informada';
          node<HTMLElement>('station-result').hidden = false;
        } catch (error) {
          if (ticket !== this.generation) return;
          node('station-error').textContent = error instanceof ApiError && error.status === 404
            ? 'Posto não encontrado.'
            : errorMessage(error);
        } finally {
          if (ticket === this.generation) status.textContent = '';
        }
      })();
    });
  }

  // A late answer never paints over another route.
  leave(): void {
    ++this.generation;
    this.clear();
  }

  reset(): void {
    node<HTMLInputElement>('station-id').value = '';
  }

  private clear(): void {
    node<HTMLElement>('station-result').hidden = true;
    for (const id of ['station-display-name', 'station-legal-name', 'station-address-source']) {
      node<HTMLElement>(id).textContent = '';
    }
    node('station-error').textContent = '';
    node<HTMLElement>('station-status').textContent = '';
  }
}

// B-BR-SHARE-04: /.well-known/assetlinks.json grants App Links to known Android packages only.
export const ASSET_LINK_PACKAGES = new Set(['com.abastevo', 'com.anpfuel.app']);
const RELATION = 'delegate_permission/common.handle_all_urls';
const FINGERPRINT = /^[0-9A-F]{2}(?::[0-9A-F]{2}){31}$/;

/** Returns the parsed statements, or throws naming the first problem. */
export function validateAssetLinks(text) {
  let statements;
  try {
    statements = JSON.parse(text);
  } catch {
    throw new Error('assetlinks.json is not valid JSON');
  }
  if (!Array.isArray(statements) || statements.length === 0) {
    throw new Error('assetlinks.json must be a non-empty array');
  }
  for (const [i, statement] of statements.entries()) {
    const target = statement?.target;
    if (!Array.isArray(statement?.relation) || statement.relation.length !== 1 || statement.relation[0] !== RELATION) {
      throw new Error(`assetlinks.json statement ${i} must grant only ${RELATION}`);
    }
    if (target?.namespace !== 'android_app' || !ASSET_LINK_PACKAGES.has(target.package_name)) {
      throw new Error(`assetlinks.json statement ${i} must target a known android_app package`);
    }
    const prints = target.sha256_cert_fingerprints;
    if (!Array.isArray(prints) || prints.length === 0 || !prints.every((p) => typeof p === 'string' && FINGERPRINT.test(p))) {
      throw new Error(`assetlinks.json statement ${i} needs uppercase colon-separated SHA-256 fingerprints`);
    }
  }
  return statements;
}

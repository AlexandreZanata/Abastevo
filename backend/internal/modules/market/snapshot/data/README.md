The local edition is selected by manifest.json. Without that file the API
returns 404 and the site omits Mercado. Only include the selected digest and
its manifest in a reviewed change. Retain rollback copies outside the build.
See [Mercado](../../../../../../docs/product/market.md).

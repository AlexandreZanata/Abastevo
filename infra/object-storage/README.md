# Bucket of an external storage service

What the bucket of an S3-compatible service needs before the private files of the
product can live there. Nothing here is in use while the Secret
`abastevo-object-storage` does not exist: the files are in the
[own storage](../k8s/staging/README.md).

| File | What it is |
|------|------------|
| `access-policy.json` | Rights of the only key: list the bucket; read, write and delete its files. |
| `bucket-policy.json` | Refuses requests without TLS. |
| `lifecycle.json` | One day for `q/`, `f/`, `org/`, `claims/`, `training/` and `helpdesk-q/`. `test-manifests.py` keeps it equal to the own storage. |

Replace `BUCKET-NAME` in both policies. The files are in the format of AWS; another
service has the same choices under its own names.

## The bucket

- A bucket for this product only, with a name without dots, in one region.
- **All public access blocked**, no ACL, no website, no public address. No CORS:
  phones and browsers never talk to it.
- **Versioning never on.** A deleted photo would stay as an older version. A bucket
  that had it once keeps marking deletions, and the product refuses it: make
  another one. No object lock, replication or recovery of deleted files, for the
  same reason.
- Encryption of the service with its own keys, as AWS does by default. The product
  sends no encryption header and has no right to use another key.
- Access logs off.
- `driver-photos/`, `helpdesk/` and `fiscal/` have **no expiry**: only the product deletes those
  files, and nothing deletes a fiscal document. A rule without a prefix would erase them.

On AWS, with the operator's own login and never on a server:

```sh
aws s3api create-bucket --bucket "$BUCKET" --region "$REGION" \
  --create-bucket-configuration LocationConstraint="$REGION"
aws s3api put-public-access-block --bucket "$BUCKET" --public-access-block-configuration \
  BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
aws s3api put-bucket-policy --bucket "$BUCKET" --policy file://bucket-policy.json
aws s3api put-bucket-lifecycle-configuration --bucket "$BUCKET" \
  --lifecycle-configuration file://lifecycle.json
aws iam create-user --user-name abastevo-storage
aws iam put-user-policy --user-name abastevo-storage --policy-name files \
  --policy-document file://access-policy.json
```

The key of that user goes straight into the Secret, never into a file of this
repository, a chat or a log.

The endpoint is the regional one, `https://s3.<region>.amazonaws.com`: requests carry
the bucket in the path. Cloudflare R2 has an address for each account, the region
`auto`, no versioning and no bucket policy; its key is limited to one bucket with
read and write of objects.

## Proof

`ops storage check` proves these choices from each server, with a small file of its
own under each prefix. When the service shows its expiry rules, as AWS does, it proves
each rule; otherwise it asks for a look by hand. It cannot see replication, object lock
or access logs.

# AWS Signature Version 4 test vectors

These files are three vectors of the AWS Signature Version 4 test suite, as
botocore keeps them. botocore is under the Apache License 2.0. The files are
copied byte for byte and are never changed. The Apache License 2.0 asks that a
copy carries the license text and the attribution notice. They are next to this
file: `LICENSE.txt` and `NOTICE`, botocore's own files, copied on the same date
from https://raw.githubusercontent.com/boto/botocore/develop/LICENSE.txt and
https://raw.githubusercontent.com/boto/botocore/develop/NOTICE.

Date of the copy: 2026-11-07.

Source URLs (replace `<name>` with a folder name and `<ext>` with `req`,
`creq`, `sts` or `authz`):

- https://raw.githubusercontent.com/boto/botocore/develop/tests/unit/auth/aws4_testsuite/<name>/<name>.<ext>
- The suite values come from https://raw.githubusercontent.com/boto/botocore/develop/tests/unit/auth/test_sigv4.py

Vectors: `get-vanilla`, `post-x-www-form-urlencoded` (a body) and
`get-header-value-trim` (header values are trimmed and inner spaces are folded).

Suite values:

- Access key ID: `AKIDEXAMPLE`
- Secret access key: `wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY`
- Time: 2015-08-30T12:36:00Z
- Region: `us-east-1`
- Service: `service`

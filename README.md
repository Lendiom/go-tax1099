# Go Client for Tax1099.com

A very basic go client for tax1099.com's api.

## Downloading PDFs

Use `DownloadFilledForm` to download form PDFs. There are two supported request styles:

- **Single PDF:** provide `formId` and `formType`.
- **Multiple PDFs:** provide `payerTin`, `taxYear`, and `formType`.

## Looking up 1098s

`Get1098Details` returns every 1098 a payer has for a year. `Submitted` and `Not Submitted` forms are looked up separately, and the provider requires one of the two.

# Offline browser libraries

These are unmodified browser bundles from the npm registry. Their licenses are included beside them. ProjMO serves the bundles from the embedded filesystem. Rebuilding ProjMO requires no JavaScript build tools or registry access.

| Package | Archive member | Installed file | SHA-256 before gzip |
| --- | --- | --- | --- |
| [mermaid 12.4.1](https://registry.npmjs.org/mermaid/-/mermaid-12.4.1.tgz) | `package/dist/mermaid.min.js` | `mermaid.js.gz` | `9b5293fd4b93ee841010d1089147c585d2a29a7f9605070d2a0d8d3c32f90820` |
| [@highlightjs/cdn-assets 11.13.0](https://registry.npmjs.org/@highlightjs/cdn-assets/-/cdn-assets-11.13.0.tgz) | `package/highlight.min.js` | `highlight.js.gz` | `06304a5de1d3fa5b5d4029e6036b083d061e9f023f27e1ee9cc03a504fa92aba` |

To update a bundle, verify the published archive against its npm SHA-512 integrity value. Extract the indicated member, compress it with gzip at level 9 and timestamp zero, and copy the archive's `package/LICENSE` as the corresponding `.LICENSE` file. Recheck offline rendering and the sandbox restrictions with the new versions.

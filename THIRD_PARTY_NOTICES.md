# BoxMyAgent third-party notices

BoxMyAgent's own code is covered by the [Apache License 2.0](LICENSE). This document accompanies the self-hosted binary kits and preserves the notices for the software they include. The component list covers both macOS and Linux on amd64 and arm64. A particular executable can use a subset of these components.

| Component | Included code |
| --- | --- |
| `boxmyagent-install` | Go runtime and standard library, plus the embedded installation kit |
| `boxmyagent` | Go runtime and standard library, BurntSushi TOML, Gorilla WebSocket |
| `boxmyagent-mcp` | Go runtime and standard library |
| `boxmyagentd` | Go runtime and standard library, Gorilla WebSocket, go-sqlite3 and its SQLite amalgamation |

The macOS kit includes the Linux controller for use in a Linux environment. The release build uses the operating system's dynamic GNU C library for that controller. The host supplies the library and its loader.

The Python and TypeScript SDK sources, Python setup and demo scripts, and shopping cart example use BoxMyAgent code and standard runtime modules. The kits do not distribute Python, Node.js, a TypeScript compiler, a container engine, a guest image or a virtualization runtime.

## Go 1.26.12

[Go source distribution](https://go.dev/dl/go1.26.12.src.tar.gz) · [License](https://github.com/golang/go/blob/go1.26.12/LICENSE) · [Additional patent grant](https://github.com/golang/go/blob/go1.26.12/PATENTS)

The Go runtime, standard library and selected packages from the following Go subrepositories share the license and patent grant reproduced below. The package versions come from Go's [vendored module inventory](https://github.com/golang/go/blob/go1.26.12/src/vendor/modules.txt).

- [golang.org/x/crypto](https://github.com/golang/go/blob/go1.26.12/src/vendor/golang.org/x/crypto/LICENSE) `v0.46.1-0.20251210140736-7dacc380ba00`
- [golang.org/x/net](https://github.com/golang/go/blob/go1.26.12/src/vendor/golang.org/x/net/LICENSE) `v0.47.1-0.20261201172126-b562e04da1c6`
- [golang.org/x/sys](https://github.com/golang/go/blob/go1.26.12/src/vendor/golang.org/x/sys/LICENSE) `v0.39.0`
- [golang.org/x/text](https://github.com/golang/go/blob/go1.26.12/src/vendor/golang.org/x/text/LICENSE) `v0.32.0`

```text
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

```text
Additional IP Rights Grant (Patents)

"This implementation" means the copyrightable works distributed by
Google as part of the Go project.

Google hereby grants to You a perpetual, worldwide, non-exclusive,
no-charge, royalty-free, irrevocable (except as stated in this section)
patent license to make, have made, use, offer to sell, sell, import,
transfer and otherwise run, modify and propagate the contents of this
implementation of Go, where such license applies only to those patent
claims, both currently owned or controlled by Google and acquired in
the future, licensable by Google that are necessarily infringed by this
implementation of Go.  This grant does not include claims that would be
infringed only as a consequence of further modification of this
implementation.  If you or your agent or exclusive licensee institute or
order or agree to the institution of patent litigation against any
entity (including a cross-claim or counterclaim in a lawsuit) alleging
that this implementation of Go or any code incorporated within this
implementation of Go constitutes direct or contributory patent
infringement, or inducement of patent infringement, then any patent
rights granted to you under this License for this implementation of Go
shall terminate as of the date such litigation is filed.
```

## Go module dependencies

### BurntSushi TOML v1.5.0

[Source](https://github.com/BurntSushi/toml/tree/v1.5.0) · [COPYING](https://github.com/BurntSushi/toml/blob/v1.5.0/COPYING)

```text
The MIT License (MIT)

Copyright (c) 2013 TOML authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

[Struct field handling](https://github.com/BurntSushi/toml/blob/v1.5.0/type_fields.go) adapts Go's `encoding/json`. The Go license appears above.

```text
Struct field handling is adapted from code in encoding/json:

Copyright 2010 The Go Authors.  All rights reserved.
Use of this source code is governed by a BSD-style
license that can be found in the Go distribution.
```

### Gorilla WebSocket v1.5.3

[Source](https://github.com/gorilla/websocket/tree/v1.5.3) · [LICENSE](https://github.com/gorilla/websocket/blob/v1.5.3/LICENSE)

The package also includes [proxy support](https://github.com/gorilla/websocket/blob/v1.5.3/x_net_proxy.go) generated from `golang.org/x/net/proxy`, covered by the Go license above.

```text
Copyright (c) 2013 The Gorilla WebSocket Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

  Redistributions of source code must retain the above copyright notice, this
  list of conditions and the following disclaimer.

  Redistributions in binary form must reproduce the above copyright notice,
  this list of conditions and the following disclaimer in the documentation
  and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS" AND
ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### go-sqlite3 v1.14.32

[Source](https://github.com/mattn/go-sqlite3/tree/v1.14.32) · [LICENSE](https://github.com/mattn/go-sqlite3/blob/v1.14.32/LICENSE)

The Go driver includes code by Yasuhiro Matsumoto, G.J.R. Timmer and segment.com. SQLite itself carries its own notice below.

```text
The MIT License (MIT)

Copyright (c) 2014 Yasuhiro Matsumoto

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

Additional notices in the driver source files

```text
Copyright (C) 2018 G.J.R. Timmer <gjr.timmer@gmail.com>.
Copyright (C) 2018 Yasuhiro Matsumoto <mattn.jp@gmail.com>.
Copyright (C) 2018 segment.com <friends@segment.com>
Copyright (C) 2019 G.J.R. Timmer <gjr.timmer@gmail.com>.
Copyright (C) 2019 Yasuhiro Matsumoto <mattn.jp@gmail.com>.
```

[Type conversions](https://github.com/mattn/go-sqlite3/blob/v1.14.32/convert.go) include code from Go's `database/sql`. The Go license appears above.

```text
Copyright 2011 The Go Authors. All rights reserved.
Use of this source code is governed by a BSD-style
license that can be found in the LICENSE file.
```

### SQLite 3.50.4

The controller compiles SQLite from the [amalgamation included with go-sqlite3](https://github.com/mattn/go-sqlite3/blob/v1.14.32/sqlite3-binding.c). The driver's [licensing notes](https://github.com/mattn/go-sqlite3/blob/v1.14.32/README.md#license) identify `sqlite3-binding.c`, `sqlite3-binding.h` and `sqlite3ext.h` as SQLite code. See the [SQLite public-domain dedication](https://sqlite.org/copyright.html) and [upstream source archive](https://sqlite.org/2025/sqlite-amalgamation-3500400.zip).

The following notice appears in the SQLite source.

```text
The author disclaims copyright to this source code.  In place of
a legal notice, here is a blessing:

   May you do good and not evil.
   May you find forgiveness for yourself and forgive others.
   May you share freely, never taking more than you give.
```

## Additional notices from Go source files

The following notices accompany code and data used in Go's source tree. Some implementations are architecture-specific. Source comment markers have been removed for readability.

### Inferno memory copy routine for amd64

[Go source, `runtime/memmove_amd64.s`](https://github.com/golang/go/blob/go1.26.12/src/runtime/memmove_amd64.s#L1-L24)

```text
Derived from Inferno's libkern/memmove-386.s (adapted for amd64)
https://bitbucket.org/inferno-os/inferno-os/src/master/libkern/memmove-386.s

        Copyright © 1994-1999 Lucent Technologies Inc. All rights reserved.
        Revisions Copyright © 2000-2007 Vita Nuova Holdings Limited (www.vitanuova.com).  All rights reserved.
        Portions Copyright 2009 The Go Authors. All rights reserved.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.  IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

### Rijndael reference implementation

[Go source, `crypto/internal/fips140/aes/aes_generic.go`](https://github.com/golang/go/blob/go1.26.12/src/crypto/internal/fips140/aes/aes_generic.go#L8-L30)

```text
rijndael-alg-fst.c

@version 3.0 (December 2000)

Optimised ANSI C code for the Rijndael cipher (now AES)

@author Vincent Rijmen <vincent.rijmen@esat.kuleuven.ac.be>
@author Antoon Bosselaers <antoon.bosselaers@esat.kuleuven.ac.be>
@author Paulo Barreto <paulo.barreto@terra.com.br>

This code is hereby placed in the public domain.

THIS SOFTWARE IS PROVIDED BY THE AUTHORS ''AS IS'' AND ANY EXPRESS
OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE IMPLIED
WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED.  IN NO EVENT SHALL THE AUTHORS OR CONTRIBUTORS BE
LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR
BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY,
WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE
OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE,
EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### fiat-crypto generated field arithmetic

[Go source, `crypto/internal/fips140/edwards25519/scalar.go`](https://github.com/golang/go/blob/go1.26.12/src/crypto/internal/fips140/edwards25519/scalar.go#L35-L54)

```text
Copyright (c) 2015-2020 The fiat-crypto Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

    1. Redistributions of source code must retain the above copyright
    notice, this list of conditions and the following disclaimer.

THIS SOFTWARE IS PROVIDED BY the fiat-crypto authors "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO,
THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR
PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL Berkeley Software Design,
Inc. BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL,
EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO,
PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### SHA-512 implementation for arm64

[Go source, `crypto/internal/fips140/sha512/sha512block_arm64.s`](https://github.com/golang/go/blob/go1.26.12/src/crypto/internal/fips140/sha512/sha512block_arm64.s#L7-L9)

```text
Based on the Linux Kernel with the following comment:
Algorithm based on https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/commit/?id=fb87127bcefc17efab757606e1b1e333fd614dd0
Originally written by Ard Biesheuvel <ard.biesheuvel@linaro.org>
```

### SunPro mathematical routines

[Go source, `math/acosh.go`](https://github.com/golang/go/blob/go1.26.12/src/math/acosh.go#L13-L18)

```text
Copyright (C) 1993 by Sun Microsystems, Inc. All rights reserved.

Developed at SunPro, a Sun Microsystems, Inc. business.
Permission to use, copy, modify, and distribute this
software is freely granted, provided that this notice
is preserved.
```

### SunSoft cube root

[Go source, `math/cbrt.go`](https://github.com/golang/go/blob/go1.26.12/src/math/cbrt.go#L11-L16)

```text
Copyright (C) 1993 by Sun Microsystems, Inc. All rights reserved.

Developed at SunSoft, a Sun Microsystems, Inc. business.
Permission to use, copy, modify, and distribute this
software is freely granted, provided that this notice
is preserved.
```

### Sun Microsystems exponential function

[Go source, `math/exp.go`](https://github.com/golang/go/blob/go1.26.12/src/math/exp.go#L29-L33)

```text
Copyright (C) 2004 by Sun Microsystems, Inc. All rights reserved.

Permission to use, copy, modify, and distribute this
software is freely granted, provided that this notice
is preserved.
```

### Cephes mathematical routines

[Go source, `math/atan.go`](https://github.com/golang/go/blob/go1.26.12/src/math/atan.go#L36-L52)

```text
Cephes Math Library Release 2.8:  June, 2000
Copyright 1984, 1987, 1989, 1992, 2000 by Stephen L. Moshier

The readme file at http://netlib.sandia.gov/cephes/ says:
   Some software in this archive may be from the book _Methods and
Programs for Mathematical Functions_ (Prentice-Hall or Simon & Schuster
International, 1989) or from the Cephes Mathematical Library, a
commercial product. In either event, it is copyrighted by the author.
What you see here may be used freely but it comes with no support or
guarantee.

  The two known misprints in the book are repaired here in the
source listings for the gamma function and the incomplete beta
integral.

  Stephen L. Moshier
  moshier@na-net.ornl.gov
```

### Exponential function for amd64

[Go source, `math/exp_amd64.s`](https://github.com/golang/go/blob/go1.26.12/src/math/exp_amd64.s#L7-L18)

```text
The method is based on a paper by Naoki Shibata: "Efficient evaluation
methods of elementary functions suitable for SIMD computation", Proc.
of International Supercomputing Conference 2010 (ISC'10), pp. 25 -- 32
(May 2010). The paper is available at
https://link.springer.com/article/10.1007/s00450-010-0108-2

The original code and the constants below are from the author's
implementation available at http://freshmeat.net/projects/sleef.
The README file says, "The software is in public domain.
You can use the software without any obligation."

This code is a simplified version of the original.
```

### Unicode data

Go includes [Unicode tables](https://github.com/golang/go/blob/go1.26.12/src/unicode/tables.go) and data for normalization, bidirectional text and internationalized domain names. See [Unicode data files](https://www.unicode.org/Public/15.0.0/) and the [Unicode license](https://www.unicode.org/license.txt).

```text
UNICODE LICENSE V3

COPYRIGHT AND PERMISSION NOTICE

Copyright © 1991-2026 Unicode, Inc.

NOTICE TO USER: Carefully read the following legal agreement. BY
DOWNLOADING, INSTALLING, COPYING OR OTHERWISE USING DATA FILES, AND/OR
SOFTWARE, YOU UNEQUIVOCALLY ACCEPT, AND AGREE TO BE BOUND BY, ALL OF THE
TERMS AND CONDITIONS OF THIS AGREEMENT. IF YOU DO NOT AGREE, DO NOT
DOWNLOAD, INSTALL, COPY, DISTRIBUTE OR USE THE DATA FILES OR SOFTWARE.

Permission is hereby granted, free of charge, to any person obtaining a
copy of data files and any associated documentation (the "Data Files") or
software and any associated documentation (the "Software") to deal in the
Data Files or Software without restriction, including without limitation
the rights to use, copy, modify, merge, publish, distribute, and/or sell
copies of the Data Files or Software, and to permit persons to whom the
Data Files or Software are furnished to do so, provided that either (a)
this copyright and permission notice appear with all copies of the Data
Files or Software, or (b) this copyright and permission notice appear in
associated Documentation.

THE DATA FILES AND SOFTWARE ARE PROVIDED "AS IS", WITHOUT WARRANTY OF ANY
KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT OF
THIRD PARTY RIGHTS.

IN NO EVENT SHALL THE COPYRIGHT HOLDER OR HOLDERS INCLUDED IN THIS NOTICE
BE LIABLE FOR ANY CLAIM, OR ANY SPECIAL INDIRECT OR CONSEQUENTIAL DAMAGES,
OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS,
WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION,
ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THE DATA
FILES OR SOFTWARE.

Except as contained in this notice, the name of a copyright holder shall
not be used in advertising or otherwise to promote the sale, use or other
dealings in these Data Files or Software without prior written
authorization of the copyright holder.

SPDX-License-Identifier: Unicode-3.0
```

#!/usr/bin/env python3
"""Install client tools or the private TLS single-host service."""
from pathlib import Path
import sys

repo = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(repo / "deploy/install"))
from installation import main

if __name__ == "__main__":
    main(repo, {"server": ("boxmyagentd", "boxmyagentd")}, {"client": ("boxmyagent", "boxmyagent-mcp")})

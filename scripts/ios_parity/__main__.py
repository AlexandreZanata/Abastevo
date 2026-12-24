"""python3 scripts/ios_parity COMMAND. See docs/ios/parity.md."""
import sys

from cli import main

if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

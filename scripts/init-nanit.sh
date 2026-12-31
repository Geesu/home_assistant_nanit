#!/bin/sh

# The login is a command of the program now:
#
#   docker run --rm -it -v /path/to/data:/data <image> login
#
# This script is kept so that instructions that name it still work.
exec "$(dirname "$0")/../bin/nanit" login "$@"

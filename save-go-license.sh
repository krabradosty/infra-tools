#!/bin/bash -i

go-licenses save --save_path="$1" "$2"
rsync -vau "$1/" go-licenses/

#!/bin/sh
  if [ "$1" = "sys" ]
  then
      shift 1
      ./sys "$@"
  else
      ./app --config sampleconfig/fleet-cli.yaml "$@"
  fi
#!/bin/sh
if [ "$1" = "migrate" ]
  then
    ./migrate
else
    ./server
fi

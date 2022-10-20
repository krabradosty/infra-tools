#!/bin/sh
if [ "$1" = "migrate" ]
  then
    exec ./migrate
else
    exec ./server
fi

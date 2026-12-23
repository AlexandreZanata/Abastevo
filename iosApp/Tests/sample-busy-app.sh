#!/bin/bash
# Runs beside the interface tests. An app that stops answering leaves no reason in the result: after 20 busy seconds,
# write down what it does.
busy=0
while sleep 10; do
  app=$(ps -axo pid=,%cpu=,comm= | awk '$3 ~ /AnpFuel\.app\/AnpFuel$/ && $2 > 90 {print $1; exit}')
  if [ -n "$app" ]; then busy=$((busy + 1)); else busy=0; fi
  if [ "$busy" -eq 2 ]; then date -u +%T; sudo sample "$app" 3 -mayDie; fi
done

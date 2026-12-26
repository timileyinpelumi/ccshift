#!/bin/bash
# Types a demo into the recorded tmux session.   usage: drive.sh demo|handoff
t() { local s=$1 i; for ((i = 0; i < ${#s}; i++)); do tmux send-keys -t default:0 -l "${s:i:1}"; sleep 0.045; done; }
run() { t "$1"; sleep 0.3; tmux send-keys -t default:0 Enter; }
clear_screen() { tmux send-keys -t default:0 C-l; sleep 0.4; }
sleep 1.2
case "$1" in
demo)
	run "ccshift ls"; sleep 3.4
	run "# reboot"; sleep 0.5
	for w in 3 2 1; do tmux kill-window -t default:$w; sleep 0.3; done
	rm -f /demo/agents/*.json
	sleep 0.8
	clear_screen
	run "ccshift restore"; sleep 1.6
	tmux select-window -t default:0; sleep 2
	for w in 1 2 3; do tmux select-window -t default:$w; sleep 0.8; done
	tmux select-window -t default:0; sleep 0.4
	clear_screen
	run "ccshift find refund webhook"; sleep 3.4
	tmux send-keys -t default:0 Enter; sleep 0.5
	clear_screen
	run "ccshift"; sleep 1.6
	t "infra"; sleep 1.2
	tmux send-keys -t default:0 Enter; sleep 2.2
	;;
handoff)
	run "ccshift ls"; sleep 3
	run "ccshift handoff api"; sleep 6
	sleep 1
	tmux select-window -t default:0; sleep 3
	;;
esac
tmux kill-server

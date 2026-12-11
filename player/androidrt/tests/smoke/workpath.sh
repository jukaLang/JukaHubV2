#!/bin/sh
# workpath.sh — one rule for the smoke suite's scratch directory.
#
# A pasted path once carried U+F00D, an invisible private-use character, and
# made the committed smoke<U+F00D>/tmp<U+F00D> folders. smoke_work_check
# refuses that character, the invisible format characters around it, and C0
# controls, while leaving ordinary non-ASCII names (a checkout under Jörg)
# alone.
smoke_work_check() {
    case "$1" in *[[:cntrl:]]*) return 1 ;; esac
    case "$1" in
        *"$(printf '\357\200\215')"* | \
        *"$(printf '\342\200\213')"* | \
        *"$(printf '\342\200\214')"* | \
        *"$(printf '\342\200\215')"* | \
        *"$(printf '\342\200\216')"* | \
        *"$(printf '\342\200\217')"* | \
        *"$(printf '\342\201\240')"* | \
        *"$(printf '\357\273\277')"*) return 1 ;;
    esac
    return 0
}

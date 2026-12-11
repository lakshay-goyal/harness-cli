# S01 cases
Edge cases: blank directory; folder with spaces; git missing (raw error); timeout / cancelled ctx; exit 0 but "false" (inside .git); non-zero with other stderr (dubious ownership); localized git message (open question D30); huge stderr (cap, D31); GIT_DIR set by a hook in real-git test; existing repo parent.
Open: D30 locale, D31 stderr cap, D32 blank directory guard.

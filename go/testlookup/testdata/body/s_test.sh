#!/bin/bash
# test_comment() { :; }
test_one() {
  cat <<EOF
}
# not a comment in heredoc
EOF
  [ "$((1 << 2))" = 4 ] || exit 1
}
function test_two {
  echo "a # b" # comment
  echo '}'
}
test_three() { echo hi; }

<?php
if ($a):
    a();
elseif ($b):
    b();
    // trailing elseif comment
endif;

if ($a):
    a();
    // trailing if comment
else:
    c();
    // trailing else comment
endif;

while ($a):
    // only a comment
endwhile;

switch ($a):
    case 1:
        a();
        // not attached: case lists end without a nop
    default:
        // attached to the next case or nothing
endswitch;

function empty_body()
{
    // only a comment
}

class EmptyClass
{
    // only a comment
}

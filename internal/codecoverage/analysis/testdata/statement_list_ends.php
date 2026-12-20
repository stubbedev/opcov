<?php
namespace A {
    a(); // ns
}
namespace {
if (1) { a(); // ifbrace
}
if (1): a(); // ifalt
elseif (2): b(); // elseifalt
else: c(); // elsealt
endif;
if (1) { } elseif (2) { b(); // elseifbrace
} else { c(); // elsebrace
}
while (1) { a(); // whilebrace
}
while (1): a(); // whilealt
endwhile;
for (;;) { a(); // forbrace
}
for (;;): a(); // foralt
endfor;
foreach ($a as $b) { a(); // foreachbrace
}
foreach ($a as $b): a(); // foreachalt
endforeach;
declare(ticks=1) { a(); // declarebrace
}
declare(ticks=1): a(); // declarealt
enddeclare;
switch ($a): case 1: a(); // casealt
endswitch;
try { a(); // try
} catch (E $e) { a(); // catch
} finally { a(); // finally
}
{ a(); // block
}
$f = function () { a(); // closure
};
class C { public $p { get { a(); // hook
} }
  public function m() { a(); // method
  }
  // classend
}
do { a(); // dobrace
} while (0);
$o = new class { // anonend
};
enum E { case A; // enumend
}
interface I { // ifaceend
}
trait T { // traitend
}
}
// eof

<?php
foo(); // before close ?>
<?php /* only comment */ ?>
<?php
if ($a) { ?>
  html
<?php } // after brace ?>
<?php
function f() { /* c */ ?>x<?php /* d */ }
class K { } /* after class */ ?>
<?php
switch ($a) {
    case 1: ?>one<?php /* in case */ ?>
<?php
}
// last
?>

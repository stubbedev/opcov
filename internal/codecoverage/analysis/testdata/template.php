<html>
<?php // first ?>
<body>
<?php if ($a): // in if ?>
  <p><?= $b /* echo */ ?></p>
<?php elseif ($c): ?>
  <p>c</p>
<?php else: /* else */ ?>
  <p>d</p>
<?php endif; // after endif ?>
<?php foreach ($xs as $x): ?>
  <?= $x ?>
<?php endforeach ?>
<?php switch ($a): ?>
<?php case 1: // case ?>
  one
<?php endswitch ?>
<?php
function inTemplate() {
    ?>
    html in function
    <?php // after html
}
/* before close tag */ ?>
tail

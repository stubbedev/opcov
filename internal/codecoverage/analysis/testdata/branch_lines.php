<?php
abstract class A
{
    public const X = [
        'a' => 1,
    ];
    public int $p = 1 {
        get => $this->p;
        set(int $value) {
            $this->p = $value
                ?? 0;
        }
    }
    public function __construct(
        private int $a,
        private int $b,
    ) {}
    public function m(
        int $x,
    ): int {
        $list = [
            'k' => $x ? 1 : 2,
            'l' => $x
                ? 3
                : 4,
            ...($x ? [5] : [6]),
            'm' => $y
                ?? 7,
        ];
        $v = $x
            ?: $y;
        $w = $x
            ?? $y;
        foreach ($list as $k => $v) {
            echo $k;
        }
        for ($i = 0;
             $i < 10;
             $i++) {
        }
        try {
            risky();
        } catch (A
            | B $e) {
        } finally {
            cleanup();
        }
        $fn = fn ($a) =>
            $a + 1;
        $cl = function () use ($x) {
        };
        throw new Exception(
            'msg'
        );
    }
    abstract public function n();
    public function empty(): void
    {
    }
    public function oneLine(): void {}
}
interface I
{
    public function i(): void;
}
function z()
{
    // comment only
}
$s = 'multi
line
string';
$h = <<<EOT
    heredoc $x
    more
    EOT;
1;
'str';
null;
TRUE;
$q = $a
    && $b
    || $c;
if ($a
    && $b) {
    // just a comment
    $c = 1; // trailing
}

<?php
final class Holder
{
    public ?Holder $self = null;

    public function __construct(public string $name)
    {
        $this->self = $this;
    }

    public function __destruct()
    {
        if ($this->name === 'first') {
            echo "destructed between the tests\n";
            return;
        }
        echo "destructed after the last test\n";
    }
}

function hold(string $name): void
{
    new Holder($name);
}

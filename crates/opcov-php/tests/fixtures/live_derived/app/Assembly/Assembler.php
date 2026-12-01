<?php

namespace App\Assembly;

final class Assembler
{
    public function run(): string
    {
        return (new Maker())->make()->render();
    }
}

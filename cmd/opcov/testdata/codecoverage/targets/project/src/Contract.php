<?php

namespace App;

interface Contract
{
    public function run(int $times): string;
}

<?php

namespace Illuminate\Database;

interface ConnectionInterface
{
    public function select($query, $bindings = []);
}

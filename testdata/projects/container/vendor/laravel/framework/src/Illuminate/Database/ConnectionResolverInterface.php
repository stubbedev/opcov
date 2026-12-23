<?php

namespace Illuminate\Database;

interface ConnectionResolverInterface
{
    /**
     * @param  \UnitEnum|string|null  $name
     * @return \Illuminate\Database\ConnectionInterface
     */
    public function connection($name = null);
}

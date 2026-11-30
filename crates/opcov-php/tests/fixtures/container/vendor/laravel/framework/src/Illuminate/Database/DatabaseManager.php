<?php

namespace Illuminate\Database;

class DatabaseManager implements ConnectionResolverInterface
{
    /**
     * @param  \UnitEnum|string|null  $name
     * @return \Illuminate\Database\Connection
     */
    public function connection($name = null)
    {
        return new Connection();
    }
}

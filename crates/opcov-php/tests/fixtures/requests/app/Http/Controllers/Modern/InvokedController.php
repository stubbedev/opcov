<?php

namespace App\Http\Controllers\Modern;

use App\Http\Requests\StoreUser;

class InvokedController extends Controller
{
    public function __invoke(StoreUser $request)
    {
    }

    public function unrouted(StoreUser $request)
    {
    }
}

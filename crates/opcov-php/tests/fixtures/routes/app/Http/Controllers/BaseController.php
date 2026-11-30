<?php

namespace App\Http\Controllers;

use App\Services\Audit;
use Illuminate\Routing\Controller;

abstract class BaseController extends Controller
{
    public function __construct(protected Audit $audit)
    {
        $this->middleware('auth');
    }
}

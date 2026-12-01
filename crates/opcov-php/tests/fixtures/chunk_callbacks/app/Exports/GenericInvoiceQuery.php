<?php

namespace App\Exports;

use Illuminate\Database\Eloquent\Builder;

/**
 * @template TModel of \App\Exports\Invoice
 *
 * @extends \Illuminate\Database\Eloquent\Builder<TModel>
 */
final class GenericInvoiceQuery extends Builder
{
}
